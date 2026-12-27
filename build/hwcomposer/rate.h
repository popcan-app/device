#ifndef POPCAN_HWC_RATE_H
#define POPCAN_HWC_RATE_H

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

enum {
    POPCAN_IDLE_NS = 250000000LL,
    POPCAN_BOOST_NS = 50000000LL,
    POPCAN_BOOST_HOLD_NS = 400000000LL,
    POPCAN_FASTEST_NS = 33333334LL,
};

enum { POPCAN_MAX_IDS = 32, POPCAN_LIST_SIZE = 92, POPCAN_ALL = -1 };

struct popcan_active {
    int nstreams, nboosts;
    int streams[POPCAN_MAX_IDS];
    struct {
        int id;
        int64_t until_ns;
    } boosts[POPCAN_MAX_IDS];
};

static inline int popcan_id(const char* text, char** end) {
    if (*text == '*') {
        *end = (char*)text + 1;
        return POPCAN_ALL;
    }
    *end = (char*)text;
    if (*text < '0' || *text > '9') return POPCAN_ALL;
    long id = strtol(text, end, 10);
    return id > INT32_MAX ? POPCAN_ALL : (int)id;
}

// What can't be read or held counts as every display: too much drawing, never too little.
static inline void popcan_set_streams(struct popcan_active* a, const char* text) {
    a->nstreams = 0;
    if (*text == '-') return;
    for (;;) {
        char* end;
        int id = popcan_id(text, &end);
        if (id == POPCAN_ALL || a->nstreams == POPCAN_MAX_IDS || (*end != ',' && *end != '\n' && *end != 0)) {
            a->streams[0] = POPCAN_ALL;
            a->nstreams = 1;
            return;
        }
        a->streams[a->nstreams++] = id;
        if (*end != ',') return;
        text = end + 1;
    }
}

static inline void popcan_end_boosts(struct popcan_active* a, int64_t now_ns) {
    int n = 0;
    for (int i = 0; i < a->nboosts; i++) {
        if (now_ns < a->boosts[i].until_ns) a->boosts[n++] = a->boosts[i];
    }
    a->nboosts = n;
}

static inline void popcan_boost(struct popcan_active* a, const char* text, int64_t now_ns) {
    char* end;
    int id = popcan_id(text, &end);
    popcan_end_boosts(a, now_ns);
    int i = 0;
    while (i < a->nboosts && a->boosts[i].id != id) i++;
    if (i == POPCAN_MAX_IDS) {
        i = 0;
        a->nboosts = 1;
        id = POPCAN_ALL;
    } else if (i == a->nboosts) {
        a->nboosts++;
    }
    a->boosts[i].id = id;
    a->boosts[i].until_ns = now_ns + POPCAN_BOOST_HOLD_NS;
}

static inline int64_t popcan_next_end(const struct popcan_active* a) {
    int64_t end = 0;
    for (int i = 0; i < a->nboosts; i++) {
        if (!end || a->boosts[i].until_ns < end) end = a->boosts[i].until_ns;
    }
    return end;
}

static inline void popcan_list(const struct popcan_active* a, char out[POPCAN_LIST_SIZE]) {
    int ids[2 * POPCAN_MAX_IDS], n = 0;
    for (int k = 0; k < a->nstreams + a->nboosts; k++) {
        int id = k < a->nstreams ? a->streams[k] : a->boosts[k - a->nstreams].id;
        if (id == POPCAN_ALL) {
            strcpy(out, "*");
            return;
        }
        int at = 0;
        while (at < n && ids[at] < id) at++;
        if (at < n && ids[at] == id) continue;
        memmove(ids + at + 1, ids + at, (size_t)(n - at) * sizeof(int));
        ids[at] = id;
        n++;
    }
    strcpy(out, "-");
    for (int i = 0, len = 0; i < n; i++) {
        int k = snprintf(out + len, (size_t)(POPCAN_LIST_SIZE - len), i ? ",%d" : "%d", ids[i]);
        if (k >= POPCAN_LIST_SIZE - len) {
            strcpy(out, "*");
            return;
        }
        len += k;
    }
}

static inline int64_t popcan_vsync_period(int64_t base_ns, const struct popcan_active* a) {
    if (base_ns < POPCAN_FASTEST_NS) base_ns = POPCAN_FASTEST_NS;
    if (a->nstreams > 0) return base_ns;
    if (a->nboosts > 0) return base_ns < POPCAN_BOOST_NS ? POPCAN_BOOST_NS : base_ns;
    return base_ns > POPCAN_IDLE_NS ? base_ns : POPCAN_IDLE_NS;
}

#endif
