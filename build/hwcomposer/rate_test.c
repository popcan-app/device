#include "rate.h"
#include <assert.h>

int main(void) {
    int64_t base = 16666667LL;
    assert(popcan_vsync_period(base, 0, 1000, 0) == POPCAN_IDLE_NS);
    assert(popcan_vsync_period(base, 0, 1000, 2000) == POPCAN_BOOST_NS);
    assert(popcan_vsync_period(base, 0, 2000, 2000) == POPCAN_IDLE_NS);
    assert(popcan_vsync_period(base, 1, 1000, 0) == base);
    assert(popcan_vsync_period(base, 2, 1000, 2000) == base);
    return 0;
}
