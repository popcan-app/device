#include <aidl/android/hardware/nfc/BnNfc.h>
#include <android/binder_manager.h>
#include <android/binder_process.h>
#include <android/log.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/un.h>
#include <time.h>
#include <unistd.h>

#include <chrono>
#include <condition_variable>
#include <cstring>
#include <deque>
#include <functional>
#include <mutex>
#include <string>
#include <thread>
#include <vector>

#include "controller.h"

#define LOG(...) __android_log_print(ANDROID_LOG_INFO, "PopcanNfc", __VA_ARGS__)
#define ERR(...) __android_log_print(ANDROID_LOG_ERROR, "PopcanNfc", __VA_ARGS__)

using aidl::android::hardware::nfc::INfcClientCallback;
using aidl::android::hardware::nfc::NfcCloseType;
using aidl::android::hardware::nfc::NfcConfig;
using aidl::android::hardware::nfc::NfcEvent;
using aidl::android::hardware::nfc::NfcStatus;
using aidl::android::hardware::nfc::PresenceCheckAlgorithm;
using ndk::ScopedAStatus;
using popcan::nfc::Bytes;
using popcan::nfc::Controller;

namespace {

constexpr const char* kInstance = "android.hardware.nfc.INfc/default";
constexpr char kSocket[] = "popcan.nfc";
constexpr const char* kAppDir = "/data/data/app.popcan.device";
constexpr size_t kMaxLine = 140 * 1024;
constexpr size_t kMaxQueue = 4096;

int64_t now() {
    timespec t{};
    clock_gettime(CLOCK_BOOTTIME, &t);
    return int64_t(t.tv_sec) * 1000 + t.tv_nsec / 1000000;
}

class Nfc : public aidl::android::hardware::nfc::BnNfc {
  public:
    Nfc()
        : ctl_({[this](const Bytes& b) { toHost(b); }, [this](const std::string& l) { toApp(l); },
                [](const std::string& l) { LOG("%s", l.c_str()); }}),
          death_(AIBinder_DeathRecipient_new(&Nfc::died)) {
        std::thread([this] { work(); }).detach();
        std::thread([this] { serve(); }).detach();
    }

    ScopedAStatus open(const std::shared_ptr<INfcClientCallback>& cb) override {
        if (!cb) return ScopedAStatus::fromServiceSpecificError(int32_t(NfcStatus::FAILED));
        AIBinder_linkToDeath(cb->asBinder().get(), death_.get(), this);
        post([this, cb] {
            cb_ = cb;
            ctl_.powerOn(now());
            event(NfcEvent::OPEN_CPLT);
        });
        return ScopedAStatus::ok();
    }

    ScopedAStatus close(NfcCloseType) override {
        post([this] {
            ctl_.powerOff();
            event(NfcEvent::CLOSE_CPLT);
            cb_.reset();
        });
        return ScopedAStatus::ok();
    }

    ScopedAStatus coreInitialized() override {
        post([this] { event(NfcEvent::POST_INIT_CPLT); });
        return ScopedAStatus::ok();
    }

    ScopedAStatus factoryReset() override { return ScopedAStatus::ok(); }

    ScopedAStatus getConfig(NfcConfig* c) override {
        c->nfaPollBailOutMode = true;
        c->presenceCheckAlgorithm = PresenceCheckAlgorithm::ISO_DEP_NAK;
        c->nfaProprietaryCfg.protocol18092Active = 0x05;
        c->nfaProprietaryCfg.protocolBPrime = int8_t(0xFF);
        c->nfaProprietaryCfg.protocolDual = int8_t(0xFF);
        c->nfaProprietaryCfg.protocol15693 = 0x06;
        c->nfaProprietaryCfg.protocolKovio = int8_t(0x8A);
        c->nfaProprietaryCfg.protocolMifare = int8_t(0x90);
        c->nfaProprietaryCfg.discoveryPollKovio = 0x77;
        c->nfaProprietaryCfg.discoveryPollBPrime = int8_t(0xFF);
        c->nfaProprietaryCfg.discoveryListenBPrime = int8_t(0xFF);
        c->nfaProprietaryCfg.protocolChineseId = int8_t(0xFF);
        c->defaultOffHostRoute = 0x00;
        c->defaultOffHostRouteFelica = 0x00;
        c->defaultSystemCodeRoute = 0x00;
        c->defaultSystemCodePowerState = 0x3B;
        c->defaultRoute = 0x00;
        c->offHostESEPipeId = 0x00;
        c->offHostSIMPipeId = 0x00;
        c->maxIsoDepTransceiveLength = 0xFEFF;
        c->defaultIsoDepRoute = 0x00;
        c->t4tNfceeEnable = false;
        return ScopedAStatus::ok();
    }

    ScopedAStatus powerCycle() override {
        post([this] {
            ctl_.powerOff();
            ctl_.powerOn(now());
            event(NfcEvent::OPEN_CPLT);
        });
        return ScopedAStatus::ok();
    }

    ScopedAStatus preDiscover() override {
        post([this] { event(NfcEvent::PRE_DISCOVER_CPLT); });
        return ScopedAStatus::ok();
    }

    ScopedAStatus write(const std::vector<uint8_t>& data, int32_t* ret) override {
        *ret = int32_t(data.size());
        if (!post([this, data] { ctl_.fromHost(data.data(), data.size(), now()); })) *ret = 0;
        return ScopedAStatus::ok();
    }

    ScopedAStatus setEnableVerboseLogging(bool on) override {
        verbose_ = on;
        return ScopedAStatus::ok();
    }

    ScopedAStatus isVerboseLoggingEnabled(bool* on) override {
        *on = verbose_;
        return ScopedAStatus::ok();
    }

    ScopedAStatus controlGranted(NfcStatus* st) override {
        *st = NfcStatus::OK;
        return ScopedAStatus::ok();
    }

  private:
    static void died(void* cookie) {
        auto* self = static_cast<Nfc*>(cookie);
        self->post([self] {
            self->ctl_.powerOff();
            self->cb_.reset();
        });
    }

    bool post(std::function<void()> f) {
        std::lock_guard<std::mutex> l(mu_);
        if (queue_.size() >= kMaxQueue) {
            ERR("work queue full");
            return false;
        }
        queue_.push_back(std::move(f));
        cv_.notify_one();
        return true;
    }

    void work() {
        std::unique_lock<std::mutex> l(mu_);
        bool ticking = false;
        for (;;) {
            if (queue_.empty()) {
                if (ticking) {
                    cv_.wait_for(l, std::chrono::milliseconds(Controller::kSettleMs));
                } else {
                    cv_.wait(l);
                }
            }
            while (!queue_.empty()) {
                auto f = std::move(queue_.front());
                queue_.pop_front();
                l.unlock();
                f();
                l.lock();
            }
            l.unlock();
            ticking = ctl_.tick(now());
            l.lock();
        }
    }

    void event(NfcEvent e) {
        if (!cb_) return;
        auto st = cb_->sendEvent(e, NfcStatus::OK);
        if (!st.isOk()) ERR("sendEvent %d: %s", int(e), st.getDescription().c_str());
    }

    void toHost(const Bytes& b) {
        if (!cb_) return;
        auto st = cb_->sendData(b);
        if (!st.isOk()) ERR("sendData: %s", st.getDescription().c_str());
    }

    void toApp(const std::string& line) {
        std::lock_guard<std::mutex> l(clientMu_);
        sendLocked(line);
    }

    void sendLocked(const std::string& line) {
        if (client_ < 0) return;
        std::string m = line + "\n";
        if (::send(client_, m.data(), m.size(), MSG_NOSIGNAL) < 0) {
            ::shutdown(client_, SHUT_RDWR);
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
            timeval tv{1, 0};
            setsockopt(c, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));
            {
                std::lock_guard<std::mutex> l(clientMu_);
                if (client_ >= 0) ::shutdown(client_, SHUT_RDWR);
                client_ = c;
            }
            post([this, c] {
                ctl_.appGone(now());
                std::lock_guard<std::mutex> l(clientMu_);
                if (client_ != c) return;
                sendLocked("hello nfc 1");
                sendLocked(ctl_.stateLine());
            });
            std::thread([this, c] { read(c); }).detach();
        }
    }

    void read(int c) {
        std::string buf;
        char tmp[4096];
        for (;;) {
            ssize_t n = ::recv(c, tmp, sizeof(tmp), 0);
            if (n <= 0) break;
            buf.append(tmp, size_t(n));
            size_t pos;
            while ((pos = buf.find('\n')) != std::string::npos) {
                std::string line = buf.substr(0, pos);
                buf.erase(0, pos + 1);
                post([this, c, line] {
                    {
                        std::lock_guard<std::mutex> l(clientMu_);
                        if (client_ != c) return;
                    }
                    ctl_.fromApp(line, now());
                });
            }
            if (buf.size() > kMaxLine) break;
        }
        bool current;
        {
            std::lock_guard<std::mutex> l(clientMu_);
            current = client_ == c;
            if (current) client_ = -1;
        }
        ::close(c);
        if (current) post([this] { ctl_.appGone(now()); });
    }

    Controller ctl_;
    ndk::ScopedAIBinder_DeathRecipient death_;
    std::shared_ptr<INfcClientCallback> cb_;
    std::mutex mu_;
    std::condition_variable cv_;
    std::deque<std::function<void()>> queue_;
    std::mutex clientMu_;
    int client_ = -1;
    bool verbose_ = false;
};

}  // namespace

int main() {
    ABinderProcess_setThreadPoolMaxThreadCount(2);
    ABinderProcess_startThreadPool();
    auto n = ndk::SharedRefBase::make<Nfc>();
    binder_status_t st = AServiceManager_addService(n->asBinder().get(), kInstance);
    if (st != STATUS_OK) {
        ERR("register %s: %d", kInstance, st);
        return 1;
    }
    LOG("registered %s", kInstance);
    ABinderProcess_joinThreadPool();
    return 0;
}
