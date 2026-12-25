package app.popcan.device;

import java.util.HashMap;
import java.util.HashSet;
import java.util.Map;
import java.util.Set;

/** When what Android's accessibility client remembers of the screen is too old to answer from: the longer a display takes to read, the later. */
final class CacheAge {
    static final long MIN_MS = 1000, MAX_MS = 5000;
    static final int READS = 3;
    static final int MAX_DISPLAYS = 32;

    private final Map<Integer, Long> took = new HashMap<>();
    private final Set<Integer> read = new HashSet<>();
    private long emptied = -MAX_MS;

    void emptied(long now) {
        emptied = now;
        read.clear();
    }

    boolean old(int display, long now) {
        return now - emptied >= limit(display);
    }

    long limit(int display) {
        return Math.max(MIN_MS, Math.min(MAX_MS, READS * took.getOrDefault(display, 0L)));
    }

    /** All of a display was read. Only the first such read after the cache was emptied tells what one costs. */
    void read(int display, long start, long now) {
        if (read.contains(display)) return;
        if (took.size() >= MAX_DISPLAYS && !took.containsKey(display)) {
            took.clear();
            read.clear();
        }
        read.add(display);
        took.put(display, now - Math.max(start, emptied));
    }
}
