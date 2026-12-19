#ifndef POPCAN_HWC_RATE_H
#define POPCAN_HWC_RATE_H

#include <stdint.h>

enum {
    POPCAN_IDLE_NS = 250000000LL,
    POPCAN_BOOST_NS = 50000000LL,
    POPCAN_BOOST_HOLD_NS = 400000000LL,
    POPCAN_FASTEST_NS = 33333334LL,
};

static inline int64_t popcan_vsync_period(int64_t base_ns, int streams, int64_t stream_ns, int64_t now_ns, int64_t boost_until_ns) {
    if (base_ns < POPCAN_FASTEST_NS) base_ns = POPCAN_FASTEST_NS;
    int64_t boost = base_ns < POPCAN_BOOST_NS ? POPCAN_BOOST_NS : base_ns;
    if (streams > 0) {
        int64_t p = stream_ns > base_ns ? stream_ns : base_ns;
        return now_ns < boost_until_ns && p > boost ? boost : p;
    }
    if (now_ns < boost_until_ns) return boost;
    return base_ns > POPCAN_IDLE_NS ? base_ns : POPCAN_IDLE_NS;
}

static inline int64_t popcan_stream_period(int fps) {
    if (fps < 1 || fps > 1000) return 0;
    return 1000000000LL / fps;
}

#endif
