package app.popcan.device;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;

final class UiDiff {
    static final int THROTTLE_MS = 200, MIN_THROTTLE_MS = 100, MAX_THROTTLE_MS = 300;

    final List<String> added = new ArrayList<>(), removed = new ArrayList<>(), changed = new ArrayList<>();

    private UiDiff() {}

    static UiDiff of(Map<String, String> before, Map<String, String> after) {
        UiDiff d = new UiDiff();
        for (Map.Entry<String, String> e : after.entrySet()) {
            String old = before.get(e.getKey());
            if (old == null) d.added.add(e.getKey());
            else if (!old.equals(e.getValue())) d.changed.add(e.getKey());
        }
        for (String id : before.keySet()) if (!after.containsKey(id)) d.removed.add(id);
        return d;
    }

    boolean empty() {
        return added.isEmpty() && removed.isEmpty() && changed.isEmpty();
    }

    boolean largerThanSnapshot(int size) {
        int n = added.size() + changed.size();
        return n > 0 && n * 4 > Math.max(size, 1) * 3;
    }

    static int throttle(int ms) {
        if (ms <= 0) return THROTTLE_MS;
        return Math.max(MIN_THROTTLE_MS, Math.min(MAX_THROTTLE_MS, ms));
    }
}
