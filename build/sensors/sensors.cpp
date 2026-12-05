#include <aidl/android/hardware/sensors/BnSensors.h>
#include <android/binder_manager.h>
#include <android/binder_process.h>
#include <android/log.h>
#include <linux/futex.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/un.h>
#include <time.h>
#include <unistd.h>

#include <algorithm>
#include <atomic>
#include <chrono>
#include <climits>
#include <condition_variable>
#include <cstring>
#include <mutex>
#include <sstream>
#include <string>
#include <thread>
#include <vector>

#define LOG(...) __android_log_print(ANDROID_LOG_INFO, "PopcanSensors", __VA_ARGS__)
#define ERR(...) __android_log_print(ANDROID_LOG_ERROR, "PopcanSensors", __VA_ARGS__)

using aidl::android::hardware::common::fmq::MQDescriptor;
using aidl::android::hardware::common::fmq::SynchronizedReadWrite;
using aidl::android::hardware::sensors::Event;
using aidl::android::hardware::sensors::ISensors;
using aidl::android::hardware::sensors::ISensorsCallback;
using aidl::android::hardware::sensors::SensorInfo;
using aidl::android::hardware::sensors::SensorStatus;
using aidl::android::hardware::sensors::SensorType;
using ndk::ScopedAStatus;

namespace {

constexpr const char* kInstance = "android.hardware.sensors.ISensors/default";
constexpr char kSocket[] = "popcan.sensors";
constexpr const char* kAppDir = "/data/data/app.popcan.device";

enum class Kind { Vec3, Scalar, Steps };

struct Def {
    const char* name;
    const char* label;
    SensorType type;
    Kind kind;
    bool continuous;
    bool wakeUp;
    float maxRange, resolution;
    std::vector<float> initial;
};

const std::vector<Def> kSensors = {
    {"accelerometer", "Popcan Accelerometer", SensorType::ACCELEROMETER, Kind::Vec3, true, false, 78.4f, 0.0024f, {0.0f, 9.80665f, 0.0f}},
    {"magnetic_field", "Popcan Magnetometer", SensorType::MAGNETIC_FIELD, Kind::Vec3, true, false, 4900.0f, 0.15f, {0.0f, 22.0f, -40.0f}},
    {"gyroscope", "Popcan Gyroscope", SensorType::GYROSCOPE, Kind::Vec3, true, false, 34.9f, 0.001f, {0.0f, 0.0f, 0.0f}},
    {"light", "Popcan Light", SensorType::LIGHT, Kind::Scalar, false, false, 40000.0f, 1.0f, {300.0f}},
    {"pressure", "Popcan Barometer", SensorType::PRESSURE, Kind::Scalar, true, false, 1100.0f, 0.01f, {1013.25f}},
    {"proximity", "Popcan Proximity", SensorType::PROXIMITY, Kind::Scalar, false, true, 5.0f, 5.0f, {5.0f}},
    {"step_counter", "Popcan Step Counter", SensorType::STEP_COUNTER, Kind::Steps, false, false, 1e9f, 1.0f, {0.0f}},
};

int64_t now() {
    timespec t{};
    clock_gettime(CLOCK_BOOTTIME, &t);
    return int64_t(t.tv_sec) * 1000000000 + t.tv_nsec;
}

template <typename D>
void* mapGrantor(const D& d, size_t i, std::vector<std::pair<void*, size_t>>& maps) {
    auto& g = d.grantors[i];
    if (g.fdIndex < 0 || size_t(g.fdIndex) >= d.handle.fds.size()) return nullptr;
    long page = sysconf(_SC_PAGESIZE);
    int64_t start = (int64_t(g.offset) / page) * page;
    size_t len = size_t(int64_t(g.offset) - start + g.extent);
    void* p = mmap(nullptr, len, PROT_READ | PROT_WRITE, MAP_SHARED, d.handle.fds[g.fdIndex].get(), start);
    if (p == MAP_FAILED) {
        ERR("map grantor %zu: %s", i, strerror(errno));
        return nullptr;
    }
    maps.push_back({p, len});
    return static_cast<uint8_t*>(p) + (int64_t(g.offset) - start);
}

// WakeQueue drops the counts of handled wake-up events the framework writes:
// nothing here holds a wake lock for them.
class WakeQueue {
  public:
    ~WakeQueue() { reset(); }

    void init(const MQDescriptor<int32_t, SynchronizedReadWrite>& d) {
        reset();
        if (d.grantors.size() < 2) return;
        rd_ = static_cast<std::atomic<uint64_t>*>(mapGrantor(d, 0, maps_));
        wr_ = static_cast<std::atomic<uint64_t>*>(mapGrantor(d, 1, maps_));
    }

    void drain() {
        if (rd_ && wr_) rd_->store(wr_->load(std::memory_order_acquire), std::memory_order_release);
    }

  private:
    void reset() {
        for (auto& [p, len] : maps_) munmap(p, len);
        maps_.clear();
        rd_ = wr_ = nullptr;
    }

    std::vector<std::pair<void*, size_t>> maps_;
    std::atomic<uint64_t>*rd_ = nullptr, *wr_ = nullptr;
};

// EventQueue writes into the framework's event FMQ and wakes its reader the
// way libfmq's MessageQueue and EventFlag do: read and write positions are
// byte counters in shared memory, the data region is a ring, and the flag
// word is a futex.
class EventQueue {
  public:
    ~EventQueue() { reset(); }

    bool init(const MQDescriptor<Event, SynchronizedReadWrite>& d) {
        reset();
        if (d.grantors.size() < 4 || d.quantum != int32_t(sizeof(Event))) {
            ERR("event queue: %zu grantors, quantum %d, Event is %zu bytes", d.grantors.size(), d.quantum, sizeof(Event));
            return false;
        }
        rd_ = static_cast<std::atomic<uint64_t>*>(map(d, 0));
        wr_ = static_cast<std::atomic<uint64_t>*>(map(d, 1));
        data_ = static_cast<uint8_t*>(map(d, 2));
        flag_ = static_cast<std::atomic<uint32_t>*>(map(d, 3));
        size_ = uint64_t(d.grantors[2].extent);
        return rd_ && wr_ && data_ && flag_ && size_ >= sizeof(Event);
    }

    bool write(const std::vector<Event>& events) {
        if (!data_ || events.empty()) return false;
        uint64_t bytes = events.size() * sizeof(Event);
        uint64_t w = wr_->load(std::memory_order_relaxed), r = rd_->load(std::memory_order_acquire);
        if (size_ - (w - r) < bytes) return false;
        auto* src = reinterpret_cast<const uint8_t*>(events.data());
        uint64_t off = w % size_, first = std::min(bytes, size_ - off);
        memcpy(data_ + off, src, first);
        memcpy(data_, src + first, bytes - first);
        wr_->store(w + bytes, std::memory_order_release);
        uint32_t bits = uint32_t(ISensors::EVENT_QUEUE_FLAG_BITS_READ_AND_PROCESS);
        uint32_t old = flag_->fetch_or(bits);
        if (~old & bits) syscall(SYS_futex, reinterpret_cast<uint32_t*>(flag_), FUTEX_WAKE_BITSET, INT_MAX, nullptr, nullptr, bits);
        return true;
    }

  private:
    void* map(const MQDescriptor<Event, SynchronizedReadWrite>& d, size_t i) { return mapGrantor(d, i, maps_); }

    void reset() {
        for (auto& [p, len] : maps_) munmap(p, len);
        maps_.clear();
        rd_ = wr_ = nullptr;
        data_ = nullptr;
        flag_ = nullptr;
        size_ = 0;
    }

    std::vector<std::pair<void*, size_t>> maps_;
    std::atomic<uint64_t>*rd_ = nullptr, *wr_ = nullptr;
    std::atomic<uint32_t>* flag_ = nullptr;
    uint8_t* data_ = nullptr;
    uint64_t size_ = 0;
};

struct State {
    bool active = false;
    int64_t period = 200000000;
    int64_t next = 0;
    bool dirty = false;
    std::vector<float> values;
};

class Sensors : public aidl::android::hardware::sensors::BnSensors {
  public:
    Sensors() : state_(kSensors.size()) {
        for (size_t i = 0; i < kSensors.size(); i++) state_[i].values = kSensors[i].initial;
        std::thread([this] { loop(); }).detach();
        std::thread([this] { serve(); }).detach();
    }

    ScopedAStatus activate(int32_t handle, bool enabled) override {
        std::lock_guard<std::mutex> l(mu_);
        size_t i;
        if (!index(handle, &i)) return bad();
        state_[i].active = enabled;
        state_[i].next = now();
        state_[i].dirty = enabled;
        announceLocked(i);
        cv_.notify_all();
        return ScopedAStatus::ok();
    }

    ScopedAStatus batch(int32_t handle, int64_t period, int64_t) override {
        std::lock_guard<std::mutex> l(mu_);
        size_t i;
        if (!index(handle, &i)) return bad();
        state_[i].period = std::clamp<int64_t>(period, 10000000, 1000000000);
        if (state_[i].active) announceLocked(i);
        cv_.notify_all();
        return ScopedAStatus::ok();
    }

    ScopedAStatus configDirectReport(int32_t, int32_t, ISensors::RateLevel, int32_t*) override { return unsupported(); }

    ScopedAStatus flush(int32_t handle) override {
        std::lock_guard<std::mutex> l(mu_);
        size_t i;
        if (!index(handle, &i) || !state_[i].active) return bad();
        Event e;
        e.timestamp = 0;
        e.sensorHandle = handle;
        e.sensorType = SensorType::META_DATA;
        Event::EventPayload::MetaData m;
        m.what = Event::EventPayload::MetaData::MetaDataEventType::META_DATA_FLUSH_COMPLETE;
        e.payload.set<Event::EventPayload::meta>(m);
        queue_.write({e});
        return ScopedAStatus::ok();
    }

    ScopedAStatus getSensorsList(std::vector<SensorInfo>* out) override {
        for (size_t i = 0; i < kSensors.size(); i++) {
            const Def& d = kSensors[i];
            SensorInfo s;
            s.sensorHandle = int32_t(i + 1);
            s.name = d.label;
            s.vendor = "Popcan";
            s.version = 1;
            s.type = d.type;
            s.maxRange = d.maxRange;
            s.resolution = d.resolution;
            s.power = 0.1f;
            s.minDelayUs = d.continuous ? 10000 : 0;
            s.maxDelayUs = d.continuous ? 1000000 : 0;
            s.flags = (d.continuous ? int32_t(SensorInfo::SENSOR_FLAG_BITS_CONTINUOUS_MODE) : int32_t(SensorInfo::SENSOR_FLAG_BITS_ON_CHANGE_MODE)) |
                      (d.wakeUp ? int32_t(SensorInfo::SENSOR_FLAG_BITS_WAKE_UP) : 0);
            out->push_back(s);
        }
        return ScopedAStatus::ok();
    }

    ScopedAStatus initialize(const MQDescriptor<Event, SynchronizedReadWrite>& events, const MQDescriptor<int32_t, SynchronizedReadWrite>& wake,
                             const std::shared_ptr<ISensorsCallback>& cb) override {
        std::lock_guard<std::mutex> l(mu_);
        for (size_t i = 0; i < state_.size(); i++) {
            state_[i].active = false;
            announceLocked(i);
        }
        callback_ = cb;
        wake_.init(wake);
        if (!queue_.init(events)) return ScopedAStatus::fromServiceSpecificError(ISensors::ERROR_BAD_VALUE);
        LOG("initialized, Event is %zu bytes", sizeof(Event));
        return ScopedAStatus::ok();
    }

    ScopedAStatus injectSensorData(const Event&) override { return unsupported(); }
    ScopedAStatus registerDirectChannel(const ISensors::SharedMemInfo&, int32_t*) override { return unsupported(); }
    ScopedAStatus setOperationMode(ISensors::OperationMode mode) override {
        return mode == ISensors::OperationMode::NORMAL ? ScopedAStatus::ok() : unsupported();
    }
    ScopedAStatus unregisterDirectChannel(int32_t) override { return unsupported(); }

  private:
    static ScopedAStatus bad() { return ScopedAStatus::fromServiceSpecificError(ISensors::ERROR_BAD_VALUE); }
    static ScopedAStatus unsupported() { return ScopedAStatus::fromExceptionCode(EX_UNSUPPORTED_OPERATION); }

    static bool index(int32_t handle, size_t* i) {
        if (handle < 1 || size_t(handle) > kSensors.size()) return false;
        *i = size_t(handle - 1);
        return true;
    }

    Event event(size_t i, int64_t t) const {
        const Def& d = kSensors[i];
        const auto& v = state_[i].values;
        Event e;
        e.timestamp = t;
        e.sensorHandle = int32_t(i + 1);
        e.sensorType = d.type;
        if (d.kind == Kind::Vec3) {
            Event::EventPayload::Vec3 x;
            x.x = v[0];
            x.y = v[1];
            x.z = v[2];
            x.status = SensorStatus::ACCURACY_HIGH;
            e.payload.set<Event::EventPayload::vec3>(x);
        } else if (d.kind == Kind::Steps) {
            e.payload.set<Event::EventPayload::stepCount>(int64_t(v[0]));
        } else {
            e.payload.set<Event::EventPayload::scalar>(v[0]);
        }
        return e;
    }

    void loop() {
        std::unique_lock<std::mutex> l(mu_);
        for (;;) {
            int64_t t = now(), wake = t + 1000000000;
            std::vector<Event> out;
            for (size_t i = 0; i < state_.size(); i++) {
                State& s = state_[i];
                if (!s.active) continue;
                if (kSensors[i].continuous) {
                    if (s.next <= t) {
                        out.push_back(event(i, t));
                        s.next = std::max(s.next + s.period, t);
                    }
                    wake = std::min(wake, s.next);
                } else if (s.dirty) {
                    out.push_back(event(i, t));
                }
                s.dirty = false;
            }
            wake_.drain();
            if (!out.empty() && !queue_.write(out)) ERR("event queue full, dropped %zu events", out.size());
            cv_.wait_for(l, std::chrono::nanoseconds(std::max<int64_t>(wake - now(), 1000000)));
        }
    }

    void announceLocked(size_t i) {
        std::ostringstream o;
        o << "active " << kSensors[i].name << " " << (state_[i].active ? 1 : 0) << " " << state_[i].period / 1000;
        sendLocked(o.str());
    }

    void valuesLocked(size_t i) {
        std::ostringstream o;
        o << "value " << kSensors[i].name;
        for (float f : state_[i].values) o << " " << f;
        sendLocked(o.str());
    }

    void sendLocked(const std::string& line) {
        if (client_ < 0) return;
        std::string m = line + "\n";
        if (::send(client_, m.data(), m.size(), MSG_NOSIGNAL) < 0) {
            ::close(client_);
            client_ = -1;
        }
    }

    static bool allowed(int fd) {
        ucred cred{};
        socklen_t len = sizeof(cred);
        if (getsockopt(fd, SOL_SOCKET, SO_PEERCRED, &cred, &len) != 0) return false;
        if (cred.uid == 0) return true;
        struct stat st{};
        return stat(kAppDir, &st) == 0 && st.st_uid == cred.uid;
    }

    void serve() {
        int fd = socket(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0);
        sockaddr_un a{};
        a.sun_family = AF_UNIX;
        memcpy(a.sun_path + 1, kSocket, sizeof(kSocket) - 1);
        socklen_t alen = socklen_t(offsetof(sockaddr_un, sun_path) + 1 + sizeof(kSocket) - 1);
        if (fd < 0 || bind(fd, reinterpret_cast<sockaddr*>(&a), alen) != 0 || listen(fd, 4) != 0) {
            ERR("listen @%s: %s", kSocket, strerror(errno));
            return;
        }
        for (;;) {
            int c = accept4(fd, nullptr, nullptr, SOCK_CLOEXEC);
            if (c < 0) continue;
            if (!allowed(c)) {
                ::close(c);
                continue;
            }
            {
                std::lock_guard<std::mutex> l(mu_);
                if (client_ >= 0) ::close(client_);
                client_ = c;
                sendLocked("hello sensors 1");
                for (size_t i = 0; i < state_.size(); i++) {
                    announceLocked(i);
                    valuesLocked(i);
                }
            }
            std::thread([this, c] { read(c); }).detach();
        }
    }

    void read(int c) {
        std::string buf;
        char tmp[512];
        for (;;) {
            ssize_t n = ::recv(c, tmp, sizeof(tmp), 0);
            if (n <= 0) break;
            buf.append(tmp, size_t(n));
            size_t pos;
            while ((pos = buf.find('\n')) != std::string::npos) {
                handle(buf.substr(0, pos));
                buf.erase(0, pos + 1);
            }
            if (buf.size() > 4096) break;
        }
        std::lock_guard<std::mutex> l(mu_);
        if (client_ == c) {
            ::close(client_);
            client_ = -1;
        }
    }

    void handle(const std::string& line) {
        std::istringstream in(line);
        std::string cmd, name;
        in >> cmd >> name;
        std::lock_guard<std::mutex> l(mu_);
        if (cmd != "set") {
            sendLocked("error unknown command");
            return;
        }
        for (size_t i = 0; i < kSensors.size(); i++) {
            if (name != kSensors[i].name) continue;
            std::vector<float> v;
            float f;
            while (in >> f) v.push_back(f);
            if (v.size() != kSensors[i].initial.size()) {
                sendLocked("error " + name + " takes " + std::to_string(kSensors[i].initial.size()) + " values");
                return;
            }
            state_[i].values = v;
            state_[i].dirty = true;
            cv_.notify_all();
            valuesLocked(i);
            return;
        }
        sendLocked("error unknown sensor " + name);
    }

    std::mutex mu_;
    std::condition_variable cv_;
    std::vector<State> state_;
    EventQueue queue_;
    WakeQueue wake_;
    std::shared_ptr<ISensorsCallback> callback_;
    int client_ = -1;
};

}  // namespace

int main() {
    ABinderProcess_setThreadPoolMaxThreadCount(4);
    ABinderProcess_startThreadPool();
    auto s = ndk::SharedRefBase::make<Sensors>();
    binder_status_t st = AServiceManager_addService(s->asBinder().get(), kInstance);
    if (st != STATUS_OK) {
        ERR("register %s: %d", kInstance, st);
        return 1;
    }
    LOG("registered %s", kInstance);
    ABinderProcess_joinThreadPool();
    return 0;
}
