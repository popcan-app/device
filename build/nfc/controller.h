#pragma once

#include <array>
#include <cstddef>
#include <cstdint>
#include <functional>
#include <map>
#include <string>
#include <vector>

namespace popcan::nfc {

using Bytes = std::vector<uint8_t>;

std::string hex(const uint8_t* p, size_t n);
inline std::string hex(const Bytes& b) { return hex(b.data(), b.size()); }
bool unhex(const std::string& s, size_t max, Bytes* out);

class Controller {
  public:
    struct Sink {
        std::function<void(const Bytes&)> host;
        std::function<void(const std::string&)> app;
        std::function<void(const std::string&)> log;
    };

    static constexpr size_t kMaxPayload = 255;
    static constexpr size_t kMaxData = 0xFEFF + 2;
    static constexpr size_t kMaxControl = 8192;
    static constexpr int64_t kSettleMs = 30;

    explicit Controller(Sink sink);

    void powerOn(int64_t now);
    void powerOff();
    void fromHost(const uint8_t* p, size_t n, int64_t now);
    void fromApp(const std::string& line, int64_t now);
    void appGone(int64_t now);
    bool tick(int64_t now);
    std::string stateLine() const;

    enum class Rf { Off, Idle, Discovery, PollActive, ListenActive, ListenSleep, HostSelect };
    Rf rf() const { return rf_; }

  private:
    enum class Kind { None, T2t, IsoDep, Reader };

    struct Remote {
        Kind kind = Kind::None;
        int64_t gen = 0;
        Bytes nfcid1;
        std::array<uint8_t, 2> sensRes{};
        uint8_t selRes = 0;
        Bytes ats;
        bool active = false;
        int64_t notBefore = 0;
        int64_t seq = 0;
        bool awaiting = false;
        int64_t pending = 0;
    };

    struct Conn {
        bool used = false;
        uint8_t discoveryId = 0;
        uint8_t protocol = 0;
    };

    void command(uint8_t gid, uint8_t oid, const Bytes& p, int64_t now);
    void data(uint8_t conn, const Bytes& p, int64_t now);
    void core(uint8_t oid, const Bytes& p);
    void rfCommand(uint8_t oid, const Bytes& p, int64_t now);
    void nfcee(uint8_t oid, const Bytes& p);
    void android(const Bytes& p);

    void coreReset(const Bytes& p);
    void coreInit();
    void setConfig(const Bytes& p);
    void getConfig(const Bytes& p);
    void connCreate(const Bytes& p);
    void connClose(const Bytes& p);
    void discoverMap(const Bytes& p);
    void discover(const Bytes& p, int64_t now);
    void discoverSelect(const Bytes& p, int64_t now);
    void deactivate(const Bytes& p, int64_t now);
    void presence();

    void activatePoll(uint8_t iface);
    void activateListen(int64_t now);
    void dropRemote(const char* why, int64_t now);
    void field(bool on, int64_t now);
    void setRf(Rf next);
    void deactivated(const char* type, const char* reason);

    bool polling(uint8_t mode) const;
    uint8_t protocol() const;
    uint8_t interfaceFor(uint8_t protocol) const;
    int64_t reactivateDelay() const;
    void defaults();

    void send(uint8_t mt, uint8_t gid, uint8_t oid, const Bytes& payload);
    void rsp(uint8_t gid, uint8_t oid, const Bytes& payload) { send(2, gid, oid, payload); }
    void ntf(uint8_t gid, uint8_t oid, const Bytes& payload) { send(3, gid, oid, payload); }
    void sendData(uint8_t conn, const Bytes& payload);
    void credit(uint8_t conn);
    void app(const std::string& line);
    void log(const std::string& line);

    Sink sink_;
    Rf rf_ = Rf::Off;
    std::map<uint8_t, Bytes> config_;
    std::vector<std::array<uint8_t, 3>> map_;
    std::vector<std::array<uint8_t, 2>> discovery_;
    std::array<Conn, 2> conns_{};
    Remote remote_;
    uint8_t iface_ = 0;
    uint8_t observe_ = 0;
    bool remoteField_ = false;
    int64_t discoveryAt_ = 0;
    int64_t start_ = 0;
    bool controlMore_ = false;
    Bytes control_;
    uint8_t controlGid_ = 0, controlOid_ = 0;
    std::array<Bytes, 4> rx_{};
    std::array<bool, 4> rxMore_{};
    std::string lastState_;
};

}  // namespace popcan::nfc
