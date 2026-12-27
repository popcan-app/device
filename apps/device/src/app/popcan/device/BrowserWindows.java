package app.popcan.device;

import java.util.ArrayList;
import java.util.Collection;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

/** Which Chromium windows may be closed for a new one, and whether a new one stays. */
final class BrowserWindows {
    static final int LIMIT = 20, LIMIT_LOW_MEMORY = 5;
    static final long LOW_MEMORY_KB = 6500L * 1024;
    static final long STAYS_MS = 700;

    static final class Window {
        final int id, display;
        final boolean running, visible, closable;
        final long used;

        Window(int id, int display, boolean running, boolean visible, boolean closable, long used) {
            this.id = id;
            this.display = display;
            this.running = running;
            this.visible = visible;
            this.closable = closable;
            this.used = used;
        }
    }

    private BrowserWindows() {}

    /** Chromium's own rule: MultiWindowUtils.getMaxInstances. */
    static int limit(long memoryKb) {
        return memoryKb > 0 && memoryKb < LOW_MEMORY_KB ? LIMIT_LOW_MEMORY : LIMIT;
    }

    /** What stays free of agents' windows, so that the owner can open one in Chromium itself. */
    static int spare(int limit) {
        return limit <= LIMIT_LOW_MEMORY ? 1 : 2;
    }

    /** The windows of the displays, and that of the shared session on the phone's own screen also behind another session. */
    static Set<Integer> kept(Collection<Window> shared, Collection<Integer> routed) {
        Set<Integer> out = new HashSet<>(routed);
        Integer own = newest(shared, 0, false);
        if (own != null) out.add(own);
        return out;
    }

    /** The windows to close so that one more fits, or null when too few of them may be closed. */
    static List<Integer> room(Collection<Window> all, Collection<Integer> routed, int limit) {
        int excess = Math.max(0, all.size() + 1 - limit);
        List<Integer> out = idle(all, routed, excess);
        return out.size() < excess ? null : out;
    }

    /** At most so many of the windows that may be closed, the one used longest ago first. */
    static List<Integer> idle(Collection<Window> all, Collection<Integer> routed, int most) {
        List<Integer> out = new ArrayList<>();
        if (most <= 0) return out;
        List<Window> idle = new ArrayList<>();
        for (Window w : all) if (w.closable && !w.visible && !routed.contains(w.id)) idle.add(w);
        idle.sort(Comparator.<Window>comparingLong(w -> w.used).thenComparingInt(w -> w.id));
        for (Window w : idle.subList(0, Math.min(most, idle.size()))) out.add(w.id);
        return out;
    }

    static Integer newest(Collection<Window> all, int display, boolean closableOnly) {
        Integer id = null;
        for (Window w : all) {
            if (w.display == display && w.running && (w.closable || !closableOnly) && (id == null || w.id > id)) id = w.id;
        }
        return id;
    }

    /** A window Chromium has no room for exists for a moment after its process started, then goes. */
    static final class Arrival {
        private final Set<Integer> before;
        private final Map<Integer, Long> since = new HashMap<>();
        private boolean gone;

        Arrival(Set<Integer> before) {
            this.before = new HashSet<>(before);
        }

        Integer stays(Set<Integer> now, boolean started, long at) {
            for (int id : now) if (!before.contains(id)) since.putIfAbsent(id, at);
            if (since.keySet().removeIf(id -> !now.contains(id))) gone = true;
            if (!started) since.replaceAll((id, t) -> at);
            for (Map.Entry<Integer, Long> e : since.entrySet()) if (at - e.getValue() >= STAYS_MS) return e.getKey();
            return null;
        }

        /** On a slow machine the process may take longer than anybody waits. */
        Integer newest() {
            return since.isEmpty() ? null : Collections.max(since.keySet());
        }

        boolean refused() {
            return gone && since.isEmpty();
        }
    }
}
