package app.popcan.device;

import java.util.ArrayList;
import java.util.Iterator;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;

final class UiLease {
    static final long LEASE_MS = 30000;

    private final Map<Integer, Long> until = new TreeMap<>();

    void renew(int display, long now) {
        until.put(display, now + LEASE_MS);
    }

    void drop(int display) {
        until.remove(display);
    }

    void clear() {
        until.clear();
    }

    boolean has(int display) {
        return until.containsKey(display);
    }

    List<Integer> displays() {
        return new ArrayList<>(until.keySet());
    }

    List<Integer> expire(long now) {
        List<Integer> out = new ArrayList<>();
        for (Iterator<Map.Entry<Integer, Long>> it = until.entrySet().iterator(); it.hasNext();) {
            Map.Entry<Integer, Long> e = it.next();
            if (e.getValue() <= now) {
                out.add(e.getKey());
                it.remove();
            }
        }
        return out;
    }

    long next() {
        long min = -1;
        for (long t : until.values()) if (min < 0 || t < min) min = t;
        return min;
    }
}
