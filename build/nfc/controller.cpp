#include "controller.h"

#include <algorithm>
#include <cstring>
#include <sstream>

namespace popcan::nfc {

namespace {

enum : uint8_t { MT_DATA = 0, MT_CMD = 1, MT_RSP = 2, MT_NTF = 3 };
enum : uint8_t { GID_CORE = 0x0, GID_RF = 0x1, GID_NFCEE = 0x2, GID_PROP = 0xF };
enum : uint8_t {
    ST_OK = 0x00,
    ST_REJECTED = 0x01,
    ST_SYNTAX = 0x05,
    ST_SEMANTIC = 0x06,
    ST_INVALID_PARAM = 0x09,
    ST_OK_4_BIT = 0x14,
    ST_ACTIVATION_FAILED = 0xA1,
    ST_RF_TIMEOUT = 0xB2,
};
enum : uint8_t { IF_NFCEE_DIRECT = 0x00, IF_FRAME = 0x01, IF_ISO_DEP = 0x02, IF_NFC_DEP = 0x03 };
enum : uint8_t { PROTO_T2T = 0x02, PROTO_ISO_DEP = 0x04 };
enum : uint8_t { MODE_POLL_A = 0x00, MODE_LISTEN_A = 0x80 };
enum : uint8_t { DEACT_IDLE = 0x00, DEACT_SLEEP = 0x01, DEACT_SLEEP_AF = 0x02, DEACT_DISCOVERY = 0x03 };
enum : uint8_t { REASON_DH = 0x00, REASON_LINK_LOSS = 0x02 };
constexpr uint8_t kDiscoveryId = 0x01;
constexpr uint8_t kNfcee = 0x86;
constexpr uint8_t kAndroidOid = 0x0C;
constexpr uint8_t kTotalDuration = 0x00, kRfFieldInfo = 0x80;
constexpr uint8_t kManufacturerInfo[] = {5, 3, 3, 19, 4, 25, 1, 7, 0, 0, 68, 100, 214, 0, 0, 90, 172, 0, 0, 0, 1, 44, 176, 153, 243, 0};

const char* rfName(Controller::Rf rf) {
    switch (rf) {
        case Controller::Rf::Off: return "off";
        case Controller::Rf::Idle: return "idle";
        case Controller::Rf::Discovery: return "discovery";
        case Controller::Rf::PollActive: return "poll-active";
        case Controller::Rf::ListenActive: return "listen-active";
        case Controller::Rf::ListenSleep: return "listen-sleep";
        case Controller::Rf::HostSelect: return "host-select";
    }
    return "off";
}

const char* deactName(uint8_t type) {
    switch (type) {
        case DEACT_IDLE: return "idle";
        case DEACT_SLEEP:
        case DEACT_SLEEP_AF: return "sleep";
        default: return "discovery";
    }
}

bool parseGen(const std::string& s, int64_t* out) {
    if (s.empty() || s.size() > 18) return false;
    int64_t v = 0;
    for (char c : s) {
        if (c < '0' || c > '9') return false;
        v = v * 10 + (c - '0');
    }
    if (v <= 0) return false;
    *out = v;
    return true;
}

}  // namespace

std::string hex(const uint8_t* p, size_t n) {
    static const char* d = "0123456789abcdef";
    std::string s(n * 2, '0');
    for (size_t i = 0; i < n; i++) {
        s[2 * i] = d[p[i] >> 4];
        s[2 * i + 1] = d[p[i] & 0xF];
    }
    return s;
}

bool unhex(const std::string& s, size_t max, Bytes* out) {
    if (s.size() % 2 || s.size() / 2 > max) return false;
    auto nib = [](char c) -> int {
        if (c >= '0' && c <= '9') return c - '0';
        if (c >= 'a' && c <= 'f') return c - 'a' + 10;
        if (c >= 'A' && c <= 'F') return c - 'A' + 10;
        return -1;
    };
    out->clear();
    out->reserve(s.size() / 2);
    for (size_t i = 0; i < s.size(); i += 2) {
        int h = nib(s[i]), l = nib(s[i + 1]);
        if (h < 0 || l < 0) return false;
        out->push_back(uint8_t(h << 4 | l));
    }
    return true;
}

Controller::Controller(Sink sink) : sink_(std::move(sink)) { defaults(); }

void Controller::defaults() {
    config_.clear();
    auto set = [this](uint8_t id, Bytes v) { config_[id] = std::move(v); };
    set(0x00, {0xe8, 0x03});
    set(0x02, {0x01});
    set(0x03, {0x02});
    set(0x08, {0x00});
    set(0x09, {0xff});
    set(0x10, {0x00});
    set(0x11, {0x00});
    set(0x12, {0x00});
    set(0x13, {0x00});
    set(0x14, {0xff});
    set(0x18, {0x01});
    set(0x19, {0x00});
    set(0x1A, {0xff});
    set(0x20, {});
    set(0x21, {0x00});
    set(0x28, {0x00});
    set(0x29, {});
    set(0x2A, {0x30});
    set(0x2F, {0xff});
    set(0x30, {0x10});
    set(0x31, {0x0c});
    set(0x32, {0x60});
    set(0x33, {0x08, 0x00, 0x00, 0x00});
    set(0x38, {0x01});
    set(0x39, {0x08, 0x00, 0x00, 0x00});
    set(0x3A, {0x00, 0x00, 0x00, 0x00});
    set(0x3B, {0x00});
    set(0x3C, {0x00});
    set(0x3E, {0x00});
    for (uint8_t id = 0x40; id <= 0x4F; id++) set(id, Bytes(18, 0));
    set(0x50, {0x02});
    set(0x51, Bytes(8, 0xff));
    set(0x52, {0x10});
    set(0x53, {0x00, 0x00});
    set(0x55, {0x00});
    set(0x58, {0x70});
    set(0x59, {});
    set(0x5A, {});
    set(0x5B, {0x00});
    set(0x5C, {0x02});
    set(0x60, {0x0a});
    set(0x61, {});
    set(0x62, {0x30});
    set(0x68, {0x01});
    set(0x80, {0x00});
    set(0x81, {0x01});
    set(0x82, {0x1f});
    set(0x83, {0x00});
    set(0x85, {0x00});
}

void Controller::powerOn(int64_t now) {
    defaults();
    map_.clear();
    discovery_.clear();
    conns_ = {};
    observe_ = 0;
    iface_ = 0;
    remoteField_ = false;
    controlMore_ = false;
    control_.clear();
    for (auto& b : rx_) b.clear();
    rxMore_ = {};
    start_ = now;
    remote_.active = false;
    remote_.awaiting = false;
    setRf(Rf::Idle);
}

void Controller::powerOff() {
    if (remote_.active) deactivated("idle", "off");
    remote_.active = false;
    remote_.awaiting = false;
    remoteField_ = false;
    setRf(Rf::Off);
}

std::string Controller::stateLine() const {
    std::string poll, listen;
    auto add = [](std::string& s, const char* t) {
        if (s.find(t) != std::string::npos) return;
        if (!s.empty()) s += ",";
        s += t;
    };
    for (auto& d : discovery_) {
        switch (d[0]) {
            case 0x00: add(poll, "a"); break;
            case 0x01: add(poll, "b"); break;
            case 0x02: add(poll, "f"); break;
            case 0x06: add(poll, "v"); break;
            case 0x80: add(listen, "a"); break;
            case 0x81: add(listen, "b"); break;
            case 0x82: add(listen, "f"); break;
            default: break;
        }
    }
    bool off = rf_ == Rf::Off || rf_ == Rf::Idle;
    return std::string("state ") + rfName(rf_) + " poll=" + (poll.empty() || off ? "-" : poll) + " listen=" +
           (listen.empty() || off ? "-" : listen) + ((observe_ & 1) ? " observe" : "");
}

void Controller::setRf(Rf next) {
    rf_ = next;
    std::string s = stateLine();
    if (s != lastState_) {
        lastState_ = s;
        app(s);
    }
}

void Controller::fromHost(const uint8_t* p, size_t n, int64_t now) {
    while (n >= 3) {
        size_t len = p[2];
        if (n < 3 + len) {
            log("truncated NCI packet dropped");
            return;
        }
        uint8_t mt = (p[0] >> 5) & 7, pbf = (p[0] >> 4) & 1;
        Bytes payload(p + 3, p + 3 + len);
        if (rf_ == Rf::Off) {
            log("NCI packet while powered off dropped");
        } else if (mt == MT_CMD) {
            uint8_t gid = p[0] & 0xF, oid = p[1] & 0x3F;
            if (controlMore_ && (gid != controlGid_ || oid != controlOid_)) {
                controlMore_ = false;
                control_.clear();
            }
            if (control_.size() + payload.size() > kMaxControl) {
                controlMore_ = false;
                control_.clear();
                rsp(gid, oid, {ST_SYNTAX});
            } else {
                control_.insert(control_.end(), payload.begin(), payload.end());
                controlGid_ = gid;
                controlOid_ = oid;
                controlMore_ = pbf;
                if (!pbf) {
                    Bytes cmd;
                    cmd.swap(control_);
                    command(gid, oid, cmd, now);
                }
            }
        } else if (mt == MT_DATA) {
            uint8_t conn = p[0] & 0xF;
            if (conn < rx_.size()) {
                if (conn == 0) credit(0);
                Bytes& b = rx_[conn];
                if (b.size() + payload.size() > kMaxData) {
                    log("oversized data dropped");
                    b.clear();
                    rxMore_[conn] = false;
                } else {
                    b.insert(b.end(), payload.begin(), payload.end());
                    rxMore_[conn] = pbf;
                    if (!pbf) {
                        Bytes d;
                        d.swap(b);
                        data(conn, d, now);
                    }
                }
            }
        } else {
            log("unexpected NCI message type " + std::to_string(mt));
        }
        p += 3 + len;
        n -= 3 + len;
    }
    if (n) log("trailing NCI bytes dropped");
}

void Controller::command(uint8_t gid, uint8_t oid, const Bytes& p, int64_t now) {
    switch (gid) {
        case GID_CORE: core(oid, p); break;
        case GID_RF: rfCommand(oid, p, now); break;
        case GID_NFCEE: nfcee(oid, p); break;
        case GID_PROP:
            if (oid == kAndroidOid) {
                android(p);
            } else {
                rsp(gid, oid, {ST_REJECTED});
            }
            break;
        default:
            log("unsupported command gid " + std::to_string(gid) + " oid " + std::to_string(oid));
            rsp(gid, oid, {ST_REJECTED});
    }
}

void Controller::core(uint8_t oid, const Bytes& p) {
    switch (oid) {
        case 0x00: coreReset(p); break;
        case 0x01: coreInit(); break;
        case 0x02: setConfig(p); break;
        case 0x03: getConfig(p); break;
        case 0x04: connCreate(p); break;
        case 0x05: connClose(p); break;
        case 0x09: rsp(GID_CORE, oid, {p.empty() ? ST_SYNTAX : ST_OK}); break;
        default:
            log("unsupported core oid " + std::to_string(oid));
            rsp(GID_CORE, oid, {ST_REJECTED});
    }
}

void Controller::coreReset(const Bytes& p) {
    if (p.empty()) {
        rsp(GID_CORE, 0x00, {ST_SYNTAX});
        return;
    }
    bool resetConfig = p[0] == 0x01;
    if (remote_.active) deactivated("idle", "reset");
    if (resetConfig) defaults();
    conns_ = {};
    map_.clear();
    discovery_.clear();
    remote_.active = false;
    remote_.awaiting = false;
    for (auto& b : rx_) b.clear();
    rxMore_ = {};
    setRf(Rf::Idle);
    rsp(GID_CORE, 0x00, {ST_OK});
    Bytes n = {0x02, uint8_t(resetConfig ? 0x01 : 0x00), 0x20, 0x02, uint8_t(sizeof(kManufacturerInfo))};
    n.insert(n.end(), std::begin(kManufacturerInfo), std::end(kManufacturerInfo));
    ntf(GID_CORE, 0x00, n);
}

void Controller::coreInit() {
    rsp(GID_CORE, 0x01,
        {ST_OK, 0x18, 0x7E, 0x06, 0x00, uint8_t(conns_.size()), 0x00, 0x02, uint8_t(kMaxPayload), uint8_t(kMaxPayload), 0x01,
         0x00, 0x02, 0x04, IF_FRAME, 0x00, IF_ISO_DEP, 0x00, IF_NFC_DEP, 0x00, IF_NFCEE_DIRECT, 0x00});
}

void Controller::setConfig(const Bytes& p) {
    if (p.empty()) {
        rsp(GID_CORE, 0x02, {ST_SYNTAX, 0x00});
        return;
    }
    std::vector<std::pair<uint8_t, Bytes>> params;
    size_t i = 1;
    for (uint8_t k = 0; k < p[0]; k++) {
        if (i + 2 > p.size() || i + 2 + p[i + 1] > p.size()) {
            rsp(GID_CORE, 0x02, {ST_SYNTAX, 0x00});
            return;
        }
        params.push_back({p[i], Bytes(p.begin() + long(i + 2), p.begin() + long(i + 2 + p[i + 1]))});
        i += 2 + p[i + 1];
    }
    Bytes invalid;
    for (auto& [id, v] : params) {
        bool known = config_.count(id) || (id >= 0xA0 && id <= 0xA5);
        if (!known || (id == kTotalDuration && v.size() != 2)) {
            invalid.push_back(id);
            continue;
        }
        config_[id] = v;
    }
    Bytes r = {invalid.empty() ? ST_OK : ST_INVALID_PARAM, uint8_t(invalid.size())};
    r.insert(r.end(), invalid.begin(), invalid.end());
    rsp(GID_CORE, 0x02, r);
}

void Controller::getConfig(const Bytes& p) {
    if (p.empty() || p.size() < size_t(1) + p[0]) {
        rsp(GID_CORE, 0x03, {ST_SYNTAX, 0x00});
        return;
    }
    Bytes ok, bad;
    uint8_t nok = 0, nbad = 0;
    for (size_t i = 0; i < p[0]; i++) {
        uint8_t id = p[1 + i];
        auto it = config_.find(id);
        if (it == config_.end()) {
            bad.push_back(id);
            bad.push_back(0);
            nbad++;
        } else {
            ok.push_back(id);
            ok.push_back(uint8_t(it->second.size()));
            ok.insert(ok.end(), it->second.begin(), it->second.end());
            nok++;
        }
    }
    Bytes r = {nbad ? ST_INVALID_PARAM : ST_OK, nbad ? nbad : nok};
    const Bytes& body = nbad ? bad : ok;
    r.insert(r.end(), body.begin(), body.end());
    rsp(GID_CORE, 0x03, r);
}

void Controller::connCreate(const Bytes& p) {
    auto fail = [this](uint8_t st) { rsp(GID_CORE, 0x04, {st, 0x00, 0xff, 0x00}); };
    if (p.size() < 2) return fail(ST_SYNTAX);
    if (p[0] != 0x02) return fail(ST_REJECTED);
    int discoveryId = -1, proto = -1;
    size_t i = 2;
    for (uint8_t k = 0; k < p[1]; k++) {
        if (i + 2 > p.size() || i + 2 + p[i + 1] > p.size()) return fail(ST_SYNTAX);
        if (p[i] != 0x00) return fail(ST_REJECTED);
        if (p[i + 1] >= 1) discoveryId = p[i + 2];
        if (p[i + 1] >= 2) proto = p[i + 3];
        i += 2 + p[i + 1];
    }
    if (discoveryId < 0 || proto < 0) return fail(ST_REJECTED);
    for (auto& c : conns_) {
        if (c.used && c.discoveryId == discoveryId && c.protocol == proto) return fail(ST_REJECTED);
    }
    for (size_t k = 0; k < conns_.size(); k++) {
        if (conns_[k].used) continue;
        conns_[k] = {true, uint8_t(discoveryId), uint8_t(proto)};
        rsp(GID_CORE, 0x04, {ST_OK, uint8_t(kMaxPayload), 0xff, uint8_t(k + 2)});
        return;
    }
    fail(ST_REJECTED);
}

void Controller::connClose(const Bytes& p) {
    if (p.empty()) {
        rsp(GID_CORE, 0x05, {ST_SYNTAX});
        return;
    }
    uint8_t id = p[0] & 0xF;
    if (id < 2 || size_t(id - 2) >= conns_.size() || !conns_[id - 2].used) {
        rsp(GID_CORE, 0x05, {ST_REJECTED});
        return;
    }
    conns_[id - 2] = {};
    rsp(GID_CORE, 0x05, {ST_OK});
}

void Controller::rfCommand(uint8_t oid, const Bytes& p, int64_t now) {
    switch (oid) {
        case 0x00: discoverMap(p); break;
        case 0x01: rsp(GID_RF, oid, {ST_OK}); break;
        case 0x02: rsp(GID_RF, oid, {ST_OK, 0x00, 0x00}); break;
        case 0x03: discover(p, now); break;
        case 0x04: discoverSelect(p, now); break;
        case 0x06: deactivate(p, now); break;
        case 0x10: presence(); break;
        default:
            log("unsupported rf oid " + std::to_string(oid));
            rsp(GID_RF, oid, {ST_REJECTED});
    }
}

void Controller::discoverMap(const Bytes& p) {
    if (p.empty() || p.size() < size_t(1) + size_t(p[0]) * 3) {
        rsp(GID_RF, 0x00, {ST_SYNTAX});
        return;
    }
    map_.clear();
    for (size_t i = 0; i < p[0]; i++) map_.push_back({p[1 + 3 * i], p[2 + 3 * i], p[3 + 3 * i]});
    rsp(GID_RF, 0x00, {ST_OK});
}

void Controller::discover(const Bytes& p, int64_t now) {
    if (p.empty() || p.size() < size_t(1) + size_t(p[0]) * 2) {
        rsp(GID_RF, 0x03, {ST_SYNTAX});
        return;
    }
    if (rf_ != Rf::Idle) {
        rsp(GID_RF, 0x03, {ST_SEMANTIC});
        return;
    }
    discovery_.clear();
    for (size_t i = 0; i < p[0]; i++) discovery_.push_back({p[1 + 2 * i], p[2 + 2 * i]});
    discoveryAt_ = now;
    rsp(GID_RF, 0x03, {ST_OK});
    setRf(Rf::Discovery);
}

void Controller::discoverSelect(const Bytes& p, int64_t now) {
    (void)now;
    if (p.size() < 3) {
        rsp(GID_RF, 0x04, {ST_SYNTAX});
        return;
    }
    if (rf_ != Rf::HostSelect) {
        rsp(GID_RF, 0x04, {ST_SEMANTIC});
        return;
    }
    bool listener = remote_.kind == Kind::T2t || remote_.kind == Kind::IsoDep;
    uint8_t want = protocol() == PROTO_T2T ? IF_FRAME : IF_ISO_DEP;
    if (p[0] != kDiscoveryId || (listener && (p[1] != protocol() || p[2] != want))) {
        rsp(GID_RF, 0x04, {ST_REJECTED});
        return;
    }
    rsp(GID_RF, 0x04, {ST_OK});
    if (!listener) {
        ntf(GID_CORE, 0x07, {ST_ACTIVATION_FAILED});
        return;
    }
    activatePoll(want);
}

void Controller::deactivate(const Bytes& p, int64_t now) {
    if (p.empty()) {
        rsp(GID_RF, 0x06, {ST_SYNTAX});
        return;
    }
    uint8_t type = p[0];
    if (type > DEACT_DISCOVERY) {
        rsp(GID_RF, 0x06, {ST_SYNTAX});
        return;
    }
    Rf prev = rf_, next = rf_;
    bool ok = true;
    bool sleep = type == DEACT_SLEEP || type == DEACT_SLEEP_AF;
    switch (rf_) {
        case Rf::Off:
        case Rf::Idle: ok = false; break;
        case Rf::Discovery:
        case Rf::HostSelect:
        case Rf::ListenSleep:
            ok = type == DEACT_IDLE;
            if (ok) next = Rf::Idle;
            break;
        case Rf::PollActive:
            next = type == DEACT_IDLE ? Rf::Idle : sleep ? Rf::HostSelect : Rf::Discovery;
            break;
        case Rf::ListenActive:
            next = type == DEACT_IDLE ? Rf::Idle : sleep ? Rf::ListenSleep : Rf::Discovery;
            break;
    }
    if (!ok) {
        rsp(GID_RF, 0x06, {ST_SEMANTIC});
        return;
    }
    rf_ = next;
    rsp(GID_RF, 0x06, {ST_OK});
    bool wasActive = prev == Rf::PollActive || prev == Rf::ListenActive;
    if (wasActive) {
        if (prev == Rf::ListenActive && !sleep) field(false, now);
        ntf(GID_RF, 0x06, {type, REASON_DH});
    }
    if (remote_.kind != Kind::None && (wasActive || prev == Rf::HostSelect || prev == Rf::ListenSleep)) {
        remote_.awaiting = false;
        remote_.pending = 0;
        if (!sleep) {
            remote_.active = false;
            remote_.notBefore = now + reactivateDelay();
        }
        deactivated(deactName(type), "dh");
    }
    if (next == Rf::Discovery) discoveryAt_ = now;
    setRf(next);
}

void Controller::presence() {
    bool present = rf_ == Rf::PollActive && remote_.active && remote_.kind == Kind::IsoDep;
    if (!present) {
        rsp(GID_RF, 0x10, {ST_SEMANTIC});
        return;
    }
    rsp(GID_RF, 0x10, {ST_OK});
    ntf(GID_RF, 0x10, {ST_OK});
}

void Controller::nfcee(uint8_t oid, const Bytes& p) {
    if (oid == 0x00) {
        rsp(GID_NFCEE, 0x00, {ST_OK, 0x01});
        ntf(GID_NFCEE, 0x00, {kNfcee, 0x01, 0x00, 0x01, 0x03, 0x01, 0xc0, 0x00});
        return;
    }
    if (oid != 0x01) {
        log("unsupported nfcee oid " + std::to_string(oid));
        rsp(GID_NFCEE, oid, {ST_REJECTED});
        return;
    }
    if (p.size() < 2) {
        rsp(GID_NFCEE, 0x01, {ST_SYNTAX});
        return;
    }
    rsp(GID_NFCEE, 0x01, {ST_OK});
    if (p[0] != kNfcee) return;
    ntf(GID_NFCEE, 0x01, {ST_OK});
    if (p[1] != 0x01) return;
    sendData(0x01, {0x81, 0x43, 0xc0, 0x01});
    ntf(GID_RF, 0x0A, {0x03, 0x00, 0x03, kNfcee, 0x82, 0x03, 0x00, 0x03, kNfcee, 0x80, 0x04, 0x00, 0x03, kNfcee, 0x81, 0x04});
}

void Controller::android(const Bytes& p) {
    if (p.empty()) {
        rsp(GID_PROP, kAndroidOid, {ST_SYNTAX});
        return;
    }
    uint8_t sub = p[0];
    switch (sub) {
        case 0x00:
            rsp(GID_PROP, kAndroidOid, {sub, ST_OK, 0x00, 0x00, 0x04, 0x00, 0x01, 0x02, 0x01, 0x01, 0x01, 0x03, 0x01, 0x01, 0x04, 0x01, 0x05});
            break;
        case 0x02:
            if (p.size() < 2) {
                rsp(GID_PROP, kAndroidOid, {sub, ST_SYNTAX});
                break;
            }
            observe_ = p[1] ? 0x0F : 0x00;
            rsp(GID_PROP, kAndroidOid, {sub, ST_OK});
            setRf(rf_);
            break;
        case 0x04: rsp(GID_PROP, kAndroidOid, {sub, ST_OK, observe_}); break;
        case 0x05:
            if (p.size() < 2) {
                rsp(GID_PROP, kAndroidOid, {sub, ST_SYNTAX});
                break;
            }
            observe_ = p[1] & 0x0F;
            rsp(GID_PROP, kAndroidOid, {sub, ST_OK});
            setRf(rf_);
            break;
        case 0x06:
            rsp(GID_PROP, kAndroidOid, {sub, uint8_t(rf_ == Rf::Idle || rf_ == Rf::Discovery ? ST_OK : ST_SEMANTIC)});
            break;
        default:
            log("unsupported android sub-oid " + std::to_string(sub));
            rsp(GID_PROP, kAndroidOid, {sub, ST_REJECTED});
    }
}

void Controller::data(uint8_t conn, const Bytes& p, int64_t now) {
    (void)now;
    if (conn == 0) {
        if (remote_.kind == Kind::None) return;
        std::string g = std::to_string(remote_.gen);
        if (rf_ == Rf::PollActive && remote_.active) {
            if (p.empty() && remote_.kind == Kind::IsoDep) {
                sendData(0, {});
                return;
            }
            remote_.seq++;
            remote_.awaiting = true;
            app("data " + g + " " + std::to_string(remote_.seq) + " " + hex(p));
        } else if (rf_ == Rf::ListenActive && remote_.active) {
            app("data " + g + " " + std::to_string(remote_.pending) + " " + hex(p));
            remote_.pending = 0;
        }
        return;
    }
    if (conn >= 2 && size_t(conn - 2) < conns_.size() && conns_[conn - 2].used) {
        sendData(conn, p);
        credit(conn);
    }
}

void Controller::fromApp(const std::string& line, int64_t now) {
    std::istringstream in(line);
    std::vector<std::string> f;
    std::string w;
    while (f.size() < 8 && in >> w) f.push_back(w);
    if (f.empty()) return;
    const std::string& cmd = f[0];
    if (cmd == "state") {
        app(stateLine());
        return;
    }
    int64_t gen = 0;
    if (f.size() < 2 || !parseGen(f[1], &gen)) {
        app("error 0 bad");
        return;
    }
    std::string g = std::to_string(gen);
    if (cmd == "listen") {
        Bytes nfcid1, sens, sel, ats;
        bool t2t = f.size() == 6 && f[5] == "t2t";
        bool iso = f.size() == 7 && f[5] == "isodep";
        if ((!t2t && !iso) || !unhex(f[2], 10, &nfcid1) || (nfcid1.size() != 4 && nfcid1.size() != 7 && nfcid1.size() != 10) ||
            !unhex(f[3], 2, &sens) || sens.size() != 2 || !unhex(f[4], 1, &sel) || sel.size() != 1 ||
            (iso && (!unhex(f[6], 32, &ats) || ats.empty()))) {
            app("error " + g + " bad");
            return;
        }
        if (remote_.kind != Kind::None) {
            app("error " + g + " busy");
            return;
        }
        remote_ = Remote{};
        remote_.kind = t2t ? Kind::T2t : Kind::IsoDep;
        remote_.gen = gen;
        remote_.nfcid1 = nfcid1;
        remote_.sensRes = {sens[0], sens[1]};
        remote_.selRes = sel[0];
        remote_.ats = ats;
        tick(now);
        return;
    }
    if (cmd == "poll") {
        if (f.size() != 2) {
            app("error " + g + " bad");
            return;
        }
        if (remote_.kind != Kind::None) {
            app("error " + g + " busy");
            return;
        }
        remote_ = Remote{};
        remote_.kind = Kind::Reader;
        remote_.gen = gen;
        if (!polling(MODE_LISTEN_A) || rf_ != Rf::Discovery) app("error " + g + " not-listening");
        tick(now);
        return;
    }
    if (cmd == "gone") {
        if (remote_.kind != Kind::None && remote_.gen == gen) dropRemote("link-loss", now);
        return;
    }
    if (cmd == "data") {
        Bytes d;
        int64_t seq = 0;
        if (f.size() < 3 || f.size() > 4 || !(f[2] == "0" || parseGen(f[2], &seq)) || (f.size() == 4 && !unhex(f[3], kMaxData, &d))) {
            app("error " + g + " bad");
            return;
        }
        if (remote_.kind == Kind::None || remote_.gen != gen) return;
        if (rf_ == Rf::PollActive && remote_.active && remote_.kind != Kind::Reader) {
            if (!remote_.awaiting || seq != remote_.seq) return;
            remote_.awaiting = false;
            if (d.empty() && remote_.kind == Kind::IsoDep) {
                ntf(GID_CORE, 0x08, {ST_RF_TIMEOUT, 0x00});
                return;
            }
            if (remote_.kind == Kind::T2t) d.push_back(d.empty() ? ST_RF_TIMEOUT : d.size() == 1 && d[0] < 0x10 ? ST_OK_4_BIT : ST_OK);
            sendData(0, d);
            return;
        }
        if (rf_ == Rf::ListenActive && remote_.active && remote_.kind == Kind::Reader) {
            remote_.pending = seq;
            sendData(0, d);
            return;
        }
        app("error " + g + " not-active");
        return;
    }
    app("error " + g + " bad");
}

void Controller::appGone(int64_t now) {
    if (remote_.kind != Kind::None) dropRemote("link-loss", now);
}

void Controller::dropRemote(const char* why, int64_t now) {
    std::string g = std::to_string(remote_.gen);
    bool reader = remote_.kind == Kind::Reader;
    if (remote_.active && (rf_ == Rf::PollActive || rf_ == Rf::ListenActive || rf_ == Rf::ListenSleep)) {
        if (reader) field(false, now);
        ntf(GID_RF, 0x06, {DEACT_DISCOVERY, REASON_LINK_LOSS});
        discoveryAt_ = now;
        rf_ = Rf::Discovery;
        app("deactivated " + g + " discovery " + why);
    } else if (reader) {
        field(false, now);
    }
    remote_ = Remote{};
    setRf(rf_);
}

bool Controller::tick(int64_t now) {
    if (remote_.kind == Kind::None || remote_.active) return false;
    if (rf_ != Rf::Discovery) return true;
    if (now < discoveryAt_ + kSettleMs || now < remote_.notBefore) return true;
    if (remote_.kind == Kind::Reader) {
        if (!polling(MODE_LISTEN_A) || (observe_ & 1)) return true;
        activateListen(now);
    } else {
        if (!polling(MODE_POLL_A)) return true;
        activatePoll(interfaceFor(protocol()));
    }
    return false;
}

void Controller::activatePoll(uint8_t iface) {
    uint8_t proto = protocol();
    iface_ = iface;
    Bytes tech = {remote_.sensRes[0], remote_.sensRes[1], uint8_t(remote_.nfcid1.size())};
    tech.insert(tech.end(), remote_.nfcid1.begin(), remote_.nfcid1.end());
    tech.push_back(0x01);
    tech.push_back(remote_.selRes);
    tech.push_back(0x00);
    Bytes act;
    if (proto == PROTO_ISO_DEP) {
        act.push_back(uint8_t(remote_.ats.size()));
        act.insert(act.end(), remote_.ats.begin(), remote_.ats.end());
    }
    Bytes n = {kDiscoveryId, iface, proto, MODE_POLL_A, uint8_t(kMaxPayload), 0x01, uint8_t(tech.size())};
    n.insert(n.end(), tech.begin(), tech.end());
    n.push_back(MODE_POLL_A);
    n.push_back(0x00);
    n.push_back(0x00);
    n.push_back(uint8_t(act.size()));
    n.insert(n.end(), act.begin(), act.end());
    remote_.active = true;
    remote_.awaiting = false;
    rf_ = Rf::PollActive;
    ntf(GID_RF, 0x05, n);
    app("activated " + std::to_string(remote_.gen) + " " + (proto == PROTO_T2T ? "t2t" : "isodep"));
    setRf(rf_);
}

void Controller::activateListen(int64_t now) {
    field(true, now);
    iface_ = IF_ISO_DEP;
    remote_.active = true;
    remote_.pending = 0;
    rf_ = Rf::ListenActive;
    ntf(GID_RF, 0x05, {kDiscoveryId, IF_ISO_DEP, PROTO_ISO_DEP, MODE_LISTEN_A, uint8_t(kMaxPayload), 0x01, 0x00, MODE_LISTEN_A, 0x00, 0x00, 0x01, 0x80});
    app("activated " + std::to_string(remote_.gen) + " hce");
    setRf(rf_);
}

void Controller::field(bool on, int64_t now) {
    if (remoteField_ == on) return;
    remoteField_ = on;
    auto it = config_.find(kRfFieldInfo);
    if (it != config_.end() && !it->second.empty() && it->second[0]) ntf(GID_RF, 0x07, {uint8_t(on)});
    uint32_t ts = uint32_t((now - start_) * 1000);
    ntf(GID_PROP, kAndroidOid,
        {0x03, 0x00, 0x00, 0x06, uint8_t(ts >> 24), uint8_t(ts >> 16), uint8_t(ts >> 8), uint8_t(ts), 0xff, uint8_t(on)});
}

void Controller::deactivated(const char* type, const char* reason) {
    if (remote_.kind == Kind::None) return;
    app("deactivated " + std::to_string(remote_.gen) + " " + type + " " + reason);
}

bool Controller::polling(uint8_t mode) const {
    return std::any_of(discovery_.begin(), discovery_.end(), [mode](const std::array<uint8_t, 2>& d) { return d[0] == mode; });
}

uint8_t Controller::protocol() const { return remote_.kind == Kind::T2t ? PROTO_T2T : PROTO_ISO_DEP; }

uint8_t Controller::interfaceFor(uint8_t proto) const {
    uint8_t want = proto == PROTO_T2T ? IF_FRAME : IF_ISO_DEP;
    for (auto& m : map_) {
        if (m[0] == proto && (m[1] & 0x02) && m[2] == want) return want;
    }
    return want;
}

int64_t Controller::reactivateDelay() const {
    auto it = config_.find(kTotalDuration);
    int64_t ms = 1000;
    if (it != config_.end() && it->second.size() == 2) ms = it->second[0] | (it->second[1] << 8);
    return std::clamp<int64_t>(ms, 100, 5000);
}

void Controller::send(uint8_t mt, uint8_t gid, uint8_t oid, const Bytes& payload) {
    size_t off = 0;
    do {
        size_t len = std::min(kMaxPayload, payload.size() - off);
        bool more = off + len < payload.size();
        Bytes pkt = {uint8_t(mt << 5 | (more ? 0x10 : 0) | gid), uint8_t(oid & 0x3F), uint8_t(len)};
        pkt.insert(pkt.end(), payload.begin() + long(off), payload.begin() + long(off + len));
        if (sink_.host) sink_.host(pkt);
        off += len;
    } while (off < payload.size());
}

void Controller::sendData(uint8_t conn, const Bytes& payload) {
    size_t off = 0;
    do {
        size_t len = std::min(kMaxPayload, payload.size() - off);
        bool more = off + len < payload.size();
        Bytes pkt = {uint8_t((more ? 0x10 : 0) | (conn & 0xF)), 0x00, uint8_t(len)};
        pkt.insert(pkt.end(), payload.begin() + long(off), payload.begin() + long(off + len));
        if (sink_.host) sink_.host(pkt);
        off += len;
    } while (off < payload.size());
}

void Controller::credit(uint8_t conn) { ntf(GID_CORE, 0x06, {0x01, conn, 0x01}); }

void Controller::app(const std::string& line) {
    if (sink_.app) sink_.app(line);
}

void Controller::log(const std::string& line) {
    if (sink_.log) sink_.log(line);
}

}  // namespace popcan::nfc
