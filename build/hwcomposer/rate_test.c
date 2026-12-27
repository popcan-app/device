#include "rate.h"
#undef NDEBUG
#include <assert.h>

static void lists(const struct popcan_active* a, const char* want) {
    char got[POPCAN_LIST_SIZE];
    popcan_list(a, got);
    if (strcmp(got, want) != 0) {
        fprintf(stderr, "got %s, want %s\n", got, want);
        abort();
    }
}

static void rates(void) {
    int64_t base = 33333334LL, sixty = 16666667LL;
    struct popcan_active idle = {0}, boosted = {0}, watched = {0};
    popcan_boost(&boosted, "5", 0);
    popcan_set_streams(&watched, "0");
    assert(popcan_vsync_period(base, &idle) == POPCAN_IDLE_NS);
    assert(popcan_vsync_period(base, &boosted) == POPCAN_BOOST_NS);
    assert(popcan_vsync_period(base, &watched) == base);
    assert(popcan_vsync_period(sixty, &watched) == POPCAN_FASTEST_NS);
    assert(popcan_vsync_period(sixty, &boosted) == POPCAN_BOOST_NS);
    assert(popcan_vsync_period(0, &watched) == POPCAN_FASTEST_NS);
    assert(popcan_vsync_period(100000000LL, &watched) == 100000000LL);
}

static void streams(void) {
    struct popcan_active a = {0};
    lists(&a, "-");
    popcan_set_streams(&a, "71,0,71\n");
    lists(&a, "0,71");
    popcan_set_streams(&a, "-\n");
    lists(&a, "-");
    popcan_set_streams(&a, "*\n");
    lists(&a, "*");
    const char* unreadable[] = {"", "\n", "x", "3,", "3,x", "3 4", "99999999999"};
    for (size_t i = 0; i < sizeof(unreadable) / sizeof(*unreadable); i++) {
        popcan_set_streams(&a, unreadable[i]);
        lists(&a, "*");
    }
    char many[512] = "";
    for (int i = 0; i <= POPCAN_MAX_IDS; i++) snprintf(many + strlen(many), 8, i ? ",%d" : "%d", i);
    popcan_set_streams(&a, many);
    lists(&a, "*");
}

static void boosts(void) {
    struct popcan_active a = {0};
    int64_t hold = POPCAN_BOOST_HOLD_NS;
    popcan_set_streams(&a, "0");
    popcan_boost(&a, "900\n", 1000);
    popcan_boost(&a, "7\n", 2000);
    lists(&a, "0,7,900");
    assert(popcan_next_end(&a) == 1000 + hold);
    popcan_boost(&a, "900\n", 3000);
    assert(popcan_next_end(&a) == 2000 + hold);
    popcan_end_boosts(&a, 2000 + hold);
    lists(&a, "0,900");
    popcan_boost(&a, "*\n", 4000);
    lists(&a, "*");
    popcan_end_boosts(&a, 4000 + hold);
    lists(&a, "0");
    assert(popcan_next_end(&a) == 0);

    struct popcan_active full = {0};
    char id[16];
    for (int i = 0; i < 20; i++) {
        snprintf(id, sizeof(id), "%d", 100000 + i);
        popcan_boost(&full, id, 0);
    }
    lists(&full, "*");
    popcan_end_boosts(&full, hold);
    for (int i = 0; i <= POPCAN_MAX_IDS; i++) {
        snprintf(id, sizeof(id), "%d", i);
        popcan_boost(&full, id, 0);
    }
    assert(full.nboosts == 1);
    lists(&full, "*");
}

int main(void) {
    rates();
    streams();
    boosts();
    return 0;
}
