package app.popcan.device;

import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;

/** When each display last scrolled, so that a read can say whether its positions are those of something on the move. */
final class Scrolls {
    static final long STILL_MS = 300;
    static final long STARVED_MS = 1200;
    static final int LAST_STEP = 48;
    static final long FLING_MS = 5000;
    private static final long KEEP_MS = 60000;
    private static final long NEVER = -KEEP_MS;

    private final Map<Integer, Long> scrolled = new ConcurrentHashMap<>();
    private final Map<Integer, Long> dragged = new ConcurrentHashMap<>();
    private final Map<Integer, int[]> pages = new ConcurrentHashMap<>();
    private final Map<Integer, Boolean> midway = new ConcurrentHashMap<>();
    private volatile long hearing = NEVER;

    /** From now on scrolls are heard of; what moved before nobody told. */
    void hear(long now) {
        hearing = now;
    }

    void scrolled(int display, long now) {
        put(scrolled, display, now);
    }

    /** A page scrolled to a place. A fling ends in small steps, so after a large one the next may only be late (DECISIONS 126). */
    void page(int display, int x, int y, int maxX, int maxY, long now) {
        int[] was = pages.put(display, new int[] {x, y});
        boolean ended = was != null && end(was[0], x, maxX) && end(was[1], y, maxY);
        midway.put(display, !ended);
        scrolled(display, now);
    }

    private static boolean end(int was, int is, int max) {
        return Math.abs(is - was) <= LAST_STEP || is <= 0 || (max > 0 && is >= max);
    }

    void dragged(int display, long now) {
        put(dragged, display, now);
    }

    boolean still(int display, long now) {
        return !recent(display, now);
    }

    /** Whether a read that began at start may have seen a display (any, when negative) in the middle of a scroll. */
    boolean moving(int display, long start) {
        return recent(display, start)
                || (start - hearing < STILL_MS && start - last(dragged, display) < FLING_MS);
    }

    private boolean recent(int display, long now) {
        for (Map.Entry<Integer, Long> e : scrolled.entrySet()) {
            int d = e.getKey();
            if ((display < 0 || d == display) && now - e.getValue() < (midway.getOrDefault(d, false) ? STARVED_MS : STILL_MS)) return true;
        }
        return false;
    }

    private static void put(Map<Integer, Long> m, int display, long now) {
        m.values().removeIf(at -> now - at > KEEP_MS);
        m.put(display, now);
    }

    private static long last(Map<Integer, Long> m, int display) {
        if (display >= 0) return m.getOrDefault(display, NEVER);
        long last = NEVER;
        for (long at : m.values()) last = Math.max(last, at);
        return last;
    }
}
