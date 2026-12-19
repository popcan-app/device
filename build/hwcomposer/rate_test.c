#include "rate.h"
#include <assert.h>

int main(void) {
    int64_t base = 33333334LL;
    int64_t sixty = 16666667LL;
    int64_t ten = popcan_stream_period(10);
    assert(popcan_vsync_period(base, 0, 0, 1000, 0) == POPCAN_IDLE_NS);
    assert(popcan_vsync_period(base, 0, 0, 1000, 2000) == POPCAN_BOOST_NS);
    assert(popcan_vsync_period(base, 0, 0, 2000, 2000) == POPCAN_IDLE_NS);
    assert(popcan_vsync_period(base, 1, 0, 1000, 0) == base);
    assert(popcan_vsync_period(base, 2, 0, 1000, 2000) == base);
    assert(popcan_vsync_period(sixty, 1, 0, 1000, 0) == POPCAN_FASTEST_NS);
    assert(popcan_vsync_period(sixty, 0, 0, 1000, 2000) == POPCAN_BOOST_NS);
    assert(popcan_vsync_period(0, 1, 0, 1000, 0) == POPCAN_FASTEST_NS);
    assert(popcan_vsync_period(100000000LL, 1, 0, 1000, 0) == 100000000LL);
    assert(popcan_vsync_period(base, 1, ten, 1000, 0) == ten);
    assert(popcan_vsync_period(base, 1, ten, 1000, 2000) == POPCAN_BOOST_NS);
    assert(popcan_vsync_period(base, 1, popcan_stream_period(60), 1000, 0) == POPCAN_FASTEST_NS);
    assert(popcan_vsync_period(base, 1, popcan_stream_period(24), 1000, 2000) == popcan_stream_period(24));
    assert(popcan_stream_period(0) == 0);
    assert(popcan_stream_period(-5) == 0);
    assert(popcan_stream_period(15) == 66666666LL);
    return 0;
}
