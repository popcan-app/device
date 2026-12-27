#pragma once

#include <android/log.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/un.h>
#include <time.h>
#include <unistd.h>

#include <algorithm>
#include <atomic>
#include <chrono>
#include <condition_variable>
#include <cstring>
#include <fstream>
#include <functional>
#include <mutex>
#include <random>
#include <set>
#include <sstream>
#include <string>
#include <thread>
#include <vector>

#define LOG(...) __android_log_print(ANDROID_LOG_INFO, "PopcanBiometrics", __VA_ARGS__)
#define ERR(...) __android_log_print(ANDROID_LOG_ERROR, "PopcanBiometrics", __VA_ARGS__)

namespace popcan {

constexpr const char* kStoreDir = "/data/vendor/popcan_biometrics";
constexpr const char* kAppDir = "/data/data/app.popcan.device";

inline int64_t uptimeMs() {
    timespec t{};
    clock_gettime(CLOCK_BOOTTIME, &t);
    return int64_t(t.tv_sec) * 1000 + t.tv_nsec / 1000000;
}

inline int64_t random64() {
    static std::mt19937_64 rng{std::random_device{}()};
    static std::mutex mu;
    std::lock_guard<std::mutex> l(mu);
    int64_t v = 0;
    while (v == 0) v = int64_t(rng());
    return v;
}

class Store {
  public:
    Store(std::string modality, int32_t user)
        : path_(std::string(kStoreDir) + "/" + modality + "." + std::to_string(user)) {
        std::ifstream in(path_);
        std::string key;
        while (in >> key) {
            if (key == "auth") {
                in >> authId_;
            } else if (key == "id") {
                int32_t id;
                in >> id;
                ids_.insert(id);
            }
        }
    }

    std::vector<int32_t> ids() const { return {ids_.begin(), ids_.end()}; }
    int64_t authenticatorId() const { return ids_.empty() ? 0 : authId_; }

    int32_t add() {
        int32_t id = 1;
        while (ids_.count(id)) id++;
        ids_.insert(id);
        if (authId_ == 0) authId_ = random64();
        save();
        return id;
    }

    std::vector<int32_t> remove(const std::vector<int32_t>& ids) {
        std::vector<int32_t> removed;
        for (int32_t id : ids)
            if (ids_.erase(id)) removed.push_back(id);
        save();
        return removed;
    }

    int64_t invalidate() {
        authId_ = random64();
        save();
        return authenticatorId();
    }

  private:
    void save() const {
        std::string tmp = path_ + ".tmp";
        {
            std::ofstream out(tmp, std::ios::trunc);
            out << "auth " << authId_ << "\n";
            for (int32_t id : ids_) out << "id " << id << "\n";
        }
        rename(tmp.c_str(), path_.c_str());
    }

    std::string path_;
    std::set<int32_t> ids_;
    int64_t authId_ = 0;
};

// Bridge holds the one pending authentication of a modality and serves the
// app's control socket: it announces "auth <user> <operation>" and
// "detect <user>", "cancel", "enrolled <user> <id>", and takes "match",
// "nomatch" or "status".
class Bridge {
  public:
    using Verdict = std::function<void(bool match)>;

    explicit Bridge(std::string modality) : modality_(std::move(modality)) {}

    void start() {
        std::thread([this] { serve(); }).detach();
    }

    void begin(const char* kind, int32_t user, int64_t op, Verdict v) {
        std::lock_guard<std::mutex> l(mu_);
        pending_ = std::move(v);
        state_ = std::string(kind) + " " + std::to_string(user) + (std::string(kind) == "auth" ? " " + std::to_string(op) : "");
        sendLocked(state_);
    }

    bool cancel() {
        std::lock_guard<std::mutex> l(mu_);
        if (!pending_) return false;
        pending_ = nullptr;
        state_.clear();
        sendLocked("cancel");
        return true;
    }

    void finish() {
        std::lock_guard<std::mutex> l(mu_);
        pending_ = nullptr;
        state_.clear();
    }

    void announce(const std::string& line) {
        std::lock_guard<std::mutex> l(mu_);
        sendLocked(line);
    }

  private:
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
        sockaddr_un addr{};
        addr.sun_family = AF_UNIX;
        std::string name = "popcan.biometrics." + modality_;
        memcpy(addr.sun_path + 1, name.data(), name.size());
        socklen_t alen = offsetof(sockaddr_un, sun_path) + 1 + name.size();
        if (fd < 0 || bind(fd, reinterpret_cast<sockaddr*>(&addr), alen) != 0 || listen(fd, 4) != 0) {
            ERR("listen @%s: %s", name.c_str(), strerror(errno));
            return;
        }
        LOG("listening on @%s", name.c_str());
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
                sendLocked("hello " + modality_ + " 1");
                if (!state_.empty()) sendLocked(state_);
            }
            std::thread([this, c] { read(c); }).detach();
        }
    }

    void read(int c) {
        std::string buf;
        char tmp[256];
        for (;;) {
            ssize_t n = ::recv(c, tmp, sizeof(tmp), 0);
            if (n <= 0) break;
            buf.append(tmp, n);
            size_t pos;
            while ((pos = buf.find('\n')) != std::string::npos) {
                std::string line = buf.substr(0, pos);
                buf.erase(0, pos + 1);
                handle(line);
            }
        }
        std::lock_guard<std::mutex> l(mu_);
        if (client_ == c) {
            ::close(client_);
            client_ = -1;
        }
    }

    void handle(const std::string& line) {
        Verdict v;
        {
            std::lock_guard<std::mutex> l(mu_);
            if (line == "status") {
                sendLocked(state_.empty() ? "idle" : state_);
                return;
            }
            if (line != "match" && line != "nomatch") {
                sendLocked("error unknown command");
                return;
            }
            if (!pending_) {
                sendLocked("error nothing pending");
                return;
            }
            v = pending_;
            if (line == "match") {
                pending_ = nullptr;
                state_.clear();
            }
            sendLocked("ok " + line);
        }
        v(line == "match");
    }

    std::string modality_;
    std::mutex mu_;
    Verdict pending_;
    std::string state_;
    int client_ = -1;
};

bool registerFingerprint();
bool registerFace();

}  // namespace popcan
