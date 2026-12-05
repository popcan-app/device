#include "controller.h"

#include <cstdio>
#include <cstdlib>
#include <string>
#include <vector>

using popcan::nfc::Bytes;
using popcan::nfc::Controller;
using popcan::nfc::hex;
using popcan::nfc::unhex;

namespace {

int failures = 0;

#define EXPECT(cond)                                                    \
    do {                                                                \
        if (!(cond)) {                                                  \
            std::fprintf(stderr, "%s:%d: %s\n", __FILE__, __LINE__, #cond); \
            failures++;                                                 \
        }                                                               \
    } while (0)

struct Rig {
    std::vector<std::string> host;
    std::vector<std::string> app;
    Controller c;
    int64_t now = 1000;

    Rig()
        : c({[this](const Bytes& b) { host.push_back(hex(b)); }, [this](const std::string& l) { app.push_back(l); },
             [](const std::string&) {}}) {}

    void in(const std::string& h) {
        std::string t;
        for (char ch : h)
            if (ch != ' ') t += ch;
        Bytes b;
        if (!unhex(t, 1 << 20, &b)) std::abort();
        c.fromHost(b.data(), b.size(), now);
    }
    void line(const std::string& l) { c.fromApp(l, now); }
    void clear() {
        host.clear();
        app.clear();
    }
    bool sent(const std::string& h) const {
        for (auto& s : host)
            if (s == h) return true;
        return false;
    }
    bool said(const std::string& l) const {
        for (auto& s : app)
            if (s == l) return true;
        return false;
    }
    bool saidPrefix(const std::string& l) const {
        for (auto& s : app)
            if (s.rfind(l, 0) == 0) return true;
        return false;
    }
    void boot() {
        c.powerOn(now);
        in("20000101");
        in("20010200 00");
        clear();
    }
    void discover(const std::string& modes) {
        in("2103" + hex(Bytes{uint8_t(modes.size() / 4 * 2 + 1)}) + hex(Bytes{uint8_t(modes.size() / 4)}) + modes);
    }
};

void bootSequence() {
    Rig r;
    r.c.powerOn(r.now);
    EXPECT(r.said("state idle poll=- listen=-"));
    r.in("20000101");
    EXPECT(r.host.size() == 2);
    EXPECT(r.host[0] == "40000100");
    EXPECT(r.host[1].rfind("60001f02012002", 0) == 0);
    r.clear();
    r.in("20010200 00");
    EXPECT(r.host.size() == 1);
    EXPECT(r.host[0] == "4001160018" "7e0600" "02" "0002" "ffff" "01" "0002" "04" "0100" "0200" "0300" "0000");
}

void unknownCommandsGetStatus() {
    Rig r;
    r.boot();
    r.in("230500");
    EXPECT(r.host.back() == "43050101");
    r.in("213f00");
    EXPECT(r.host.back() == "413f0101");
    r.in("203000");
    EXPECT(r.host.back() == "40300101");
    r.in("2f0100");
    EXPECT(r.host.back() == "4f010101");
    r.in("2f0c017f");
    EXPECT(r.host.back() == "4f0c027f01");
    r.in("2f0c00");
    EXPECT(r.host.back() == "4f0c0105");
    r.in("240000");
    EXPECT(r.host.back() == "44000101");
    r.in("200200");
    EXPECT(r.host.back() == "4002020500");
    r.in("2002030133ff");
    EXPECT(r.host.back() == "4002020500");
    r.in("210403010401");
    EXPECT(r.host.back() == "41040106");
    r.in("210600");
    EXPECT(r.host.back() == "41060105");
    r.clear();
    r.in("20020a01");
    EXPECT(r.host.empty());
}

void config() {
    Rig r;
    r.boot();
    r.in("200208 02 0002f401 8001 01");
    EXPECT(r.host.back() == "4002020000");
    r.in("2003 03 02 0080");
    EXPECT(r.host.back() == "4003090002" "0002f401" "800101");
    r.in("2003 03 02 00 7f");
    EXPECT(r.host.back() == "40030409017f00");
    r.in("200204 01 7f 01 00");
    EXPECT(r.host.back() == "40020309017f");
    r.in("200204 01 00 01 05");
    EXPECT(r.host.back() == "4002030901" "00");
}

void type2Tag() {
    Rig r;
    r.boot();
    r.discover("00018001");
    EXPECT(r.host.back() == "41030100");
    EXPECT(r.said("state discovery poll=a listen=a"));
    r.clear();
    r.line("listen 1 04a1b2c3d4e5f6 4400 00 t2t");
    EXPECT(r.host.empty());
    r.now += 10;
    EXPECT(r.c.tick(r.now));
    EXPECT(r.host.empty());
    r.now += 40;
    EXPECT(!r.c.tick(r.now));
    EXPECT(r.host.size() == 1);
    EXPECT(r.host[0] == "610518" "01010200ff01" "0d" "4400" "07" "04a1b2c3d4e5f6" "0100" "00" "000000" "00");
    EXPECT(r.said("activated 1 t2t"));
    EXPECT(r.c.rf() == Controller::Rf::PollActive);
    r.clear();
    r.in("0000023004");
    EXPECT(r.sent("6006030100" "01"));
    EXPECT(r.said("data 1 1 3004"));
    r.clear();
    r.line("data 1 1 0102030405060708090a0b0c0d0e0f10");
    EXPECT(r.host.size() == 1);
    EXPECT(r.host[0] == "000011" "0102030405060708090a0b0c0d0e0f10" "00");
    r.clear();
    r.line("data 1 1 0a");
    EXPECT(r.host.empty());
    r.in("000006a20401020304");
    EXPECT(r.said("data 1 2 a20401020304"));
    r.line("data 1 2 0a");
    EXPECT(r.host.back() == "0000020a14");
    r.in("0000023000");
    r.line("data 1 3");
    EXPECT(r.host.back() == "000001b2");
    r.clear();
    r.line("gone 1");
    EXPECT(r.host.size() == 1);
    EXPECT(r.host[0] == "6106020302");
    EXPECT(r.said("deactivated 1 discovery link-loss"));
    EXPECT(r.c.rf() == Controller::Rf::Discovery);
    r.clear();
    r.line("data 1 4 00");
    EXPECT(r.host.empty());
}

void isoDepCardAndPresence() {
    Rig r;
    r.boot();
    r.discover("0001");
    r.line("listen 7 08112233 0400 20 isodep 78807002");
    r.now += 100;
    r.c.tick(r.now);
    EXPECT(r.host.back() == "61051a" "01020400ff01" "0a" "0400" "04" "08112233" "0120" "00" "000000" "05" "0478807002");
    r.clear();
    r.in("211000");
    EXPECT(r.host.size() == 2);
    EXPECT(r.host[0] == "41100100");
    EXPECT(r.host[1] == "61100100");
    r.in("00000500a4040000");
    EXPECT(r.said("data 7 1 00a4040000"));
    r.line("data 7 1");
    EXPECT(r.host.back() == "60080200b200" || r.host.back() == "600802b200");
    r.clear();
    r.line("gone 7");
    r.in("211000");
    EXPECT(r.host.back() == "41100106");
}

void hostDeactivatesAndReactivates() {
    Rig r;
    r.boot();
    r.discover("0001");
    r.line("listen 2 04a1b2c3d4e5f6 4400 00 t2t");
    r.now += 50;
    r.c.tick(r.now);
    r.clear();
    r.in("21060103");
    EXPECT(r.host.size() == 2);
    EXPECT(r.host[0] == "41060100");
    EXPECT(r.host[1] == "6106020300");
    EXPECT(r.said("deactivated 2 discovery dh"));
    r.clear();
    r.now += 500;
    EXPECT(r.c.tick(r.now));
    EXPECT(r.host.empty());
    r.now += 600;
    EXPECT(!r.c.tick(r.now));
    EXPECT(r.said("activated 2 t2t"));
    r.clear();
    r.in("21060101");
    EXPECT(r.host[1] == "6106020100");
    EXPECT(r.c.rf() == Controller::Rf::HostSelect);
    r.in("210403010401");
    EXPECT(r.host.back() == "41040101");
    r.clear();
    r.in("210403010201");
    EXPECT(r.host[0] == "41040100");
    EXPECT(r.host[1].rfind("610518010102", 0) == 0);
    r.clear();
    r.in("21060100");
    EXPECT(r.c.rf() == Controller::Rf::Idle);
    r.in("21060100");
    EXPECT(r.host.back() == "41060106");
}

void hostCardEmulation() {
    Rig r;
    r.boot();
    r.in("2002040180 0101");
    r.line("poll 5");
    EXPECT(r.said("error 5 not-listening"));
    r.line("gone 5");
    r.discover("0001" "8001");
    r.clear();
    r.line("poll 5");
    r.now += 50;
    r.c.tick(r.now);
    EXPECT(r.sent("61070101"));
    EXPECT(r.sent("6f0c0a03000006" "0000c350" "ff01"));
    EXPECT(r.host.back() == "61050c" "01020480ff01" "00" "800000" "0180");
    EXPECT(r.said("activated 5 hce"));
    r.clear();
    r.line("data 5 9 00a404000ef00102030405");
    EXPECT(r.host.size() == 1);
    EXPECT(r.host[0] == "00000b00a404000ef00102030405");
    r.in("0000029000");
    EXPECT(r.said("data 5 9 9000"));
    r.line("listen 6 08112233 0400 20 isodep 78807002");
    EXPECT(r.said("error 6 busy"));
    r.clear();
    r.line("gone 5");
    EXPECT(r.sent("61070100"));
    EXPECT(r.sent("6106020302"));
}

void segmentation() {
    Rig r;
    r.boot();
    r.discover("0001");
    r.line("listen 3 08112233 0400 20 isodep 788070020102");
    r.now += 50;
    r.c.tick(r.now);
    r.clear();
    r.in("1000ff" + std::string(510, 'a'));
    EXPECT(r.app.empty());
    EXPECT(r.host.size() == 1);
    r.in("000002bbbb");
    EXPECT(r.host.size() == 2);
    EXPECT(r.app.size() == 1);
    EXPECT(r.said("data 3 1 " + std::string(510, 'a') + "bbbb"));
    r.clear();
    r.line("data 3 1 " + std::string(1200, 'c'));
    EXPECT(r.host.size() == 3);
    EXPECT(r.host[0].substr(0, 6) == "1000ff");
    EXPECT(r.host[1].substr(0, 6) == "1000ff");
    EXPECT(r.host[2].substr(0, 6) == "00005a");
}

void badAppLines() {
    Rig r;
    r.boot();
    for (const char* l : {"", "x", "listen", "listen 0 08112233 0400 20 t2t", "listen -1 08112233 0400 20 t2t", "listen 1 0811 0400 20 t2t",
                          "listen 1 08112233 04 20 t2t", "listen 1 08112233 0400 20 isodep", "listen 1 08112233 0400 20 isodep zz",
                          "data 1", "data 1 x 00", "data 1 1 0", "poll", "poll 1 2", "gone x", "frob 1"}) {
        r.line(l);
    }
    EXPECT(r.c.rf() == Controller::Rf::Idle);
    EXPECT(!r.saidPrefix("activated"));
}

void offDropsEverything() {
    Rig r;
    r.in("20000101");
    EXPECT(r.host.empty());
    r.c.powerOn(r.now);
    r.c.powerOff();
    r.in("20000101");
    EXPECT(r.host.empty());
    EXPECT(r.said("state off poll=- listen=-"));
}

void randomInputNeverCrashes() {
    uint32_t seed = 12345;
    auto next = [&seed]() {
        seed = seed * 1103515245 + 12345;
        return (seed >> 16) & 0x7FFF;
    };
    for (int round = 0; round < 200; round++) {
        Rig r;
        r.boot();
        r.discover("00018001");
        if (round % 2) {
            r.line("listen 1 04a1b2c3d4e5f6 4400 00 t2t");
        } else {
            r.line("listen 1 08112233 0400 20 isodep 78807002");
        }
        for (int i = 0; i < 500; i++) {
            r.now += next() % 100;
            Bytes b(next() % 12);
            for (auto& x : b) x = uint8_t(next());
            if (b.size() >= 3) b[2] = uint8_t(b.size() - 3 - (next() % 2));
            r.c.fromHost(b.data(), b.size(), r.now);
            switch (next() % 6) {
                case 0: r.c.tick(r.now); break;
                case 1: r.line("data 1 " + std::to_string(next() % 4) + " " + hex(b)); break;
                case 2: r.line("gone 1"); break;
                case 3: r.line(next() % 2 ? "poll 1" : "listen 1 04a1b2c3d4e5f6 4400 00 t2t"); break;
                case 4: r.c.appGone(r.now); break;
                default: break;
            }
            r.clear();
        }
    }
}

}  // namespace

int main() {
    bootSequence();
    unknownCommandsGetStatus();
    config();
    type2Tag();
    isoDepCardAndPresence();
    hostDeactivatesAndReactivates();
    hostCardEmulation();
    segmentation();
    badAppLines();
    offDropsEverything();
    randomInputNeverCrashes();
    if (failures) {
        std::fprintf(stderr, "%d failure(s)\n", failures);
        return 1;
    }
    std::puts("ok");
    return 0;
}
