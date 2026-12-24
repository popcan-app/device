package app.popcan.device;

import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;

/** When each display last scrolled, so that a read can say whether its positions are those of something on the move. */
final class Scrolls {
    static final long STILL_MS = 300;
    static final long FLING_MS = 5000;
    private static final long KEEP_MS = 60000;
    private static final long NEVER = -KEEP_MS;

    private final Map<Integer, Long> scrolled = new ConcurrentHashMap<>();
    private final Map<Integer, Long> dragged = new ConcurrentHashMap<>();
    private volatile long hearing = NEVER;

    /** From now on scrolls are heard of; what moved before nobody told. */
    void hear(long now) {
        hearing = now;
    }

    void scrolled(int display, long now) {
        put(scrolled, display, now);
    }

    void dragged(int display, long now) {
        put(dragged, display, now);
    }

    boolean still(int display, long now) {
        return now - last(scrolled, display) >= STILL_MS;
    }

    /** Whether a read that began at start may have seen a display (any, when negative) in the middle of a scroll. */
    boolean moving(int display, long start) {
        return start - last(scrolled, display) < STILL_MS
                || (start - hearing < STILL_MS && start - last(dragged, display) < FLING_MS);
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
