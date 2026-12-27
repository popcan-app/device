package app.popcan.device;

import java.util.ArrayList;
import java.util.Collection;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;
import java.util.function.Supplier;

/** Which profile of Chromium a browser session lives in. A removed profile is never used again: its files may wait for Chromium to stop. */
final class SessionNames {
    static final String SHARED = "display_0", FOLDER = "popcan_slot_";
    private final Map<String, String> moved = new TreeMap<>();
    private final Set<String> removed = new TreeSet<>();

    SessionNames(Map<String, String> moved, Collection<String> removed) {
        this.moved.putAll(moved);
        this.removed.addAll(removed);
    }

    static boolean known(String name) {
        return name.matches("[A-Za-z0-9_-]{1,32}");
    }

    static boolean valid(String name) {
        return known(name) && !name.startsWith("display_");
    }

    /** Null when the profile this name stood for is gone and nothing was opened under it since. */
    String slot(String name) {
        if (name.isEmpty()) return SHARED;
        String slot = moved.get(name);
        if (slot != null) return slot;
        return removed.contains(name) || name.equals("default") ? null : name;
    }

    String slot(String name, Supplier<String> fresh) {
        String slot = slot(name);
        if (slot == null) moved.put(name, slot = fresh.get());
        return slot;
    }

    /** Null for a removed profile. */
    String name(String slot) {
        if (slot.equals(SHARED)) return "";
        if (removed.contains(slot)) return null;
        for (Map.Entry<String, String> e : moved.entrySet()) if (e.getValue().equals(slot)) return e.getKey();
        return slot;
    }

    void remove(String slot) {
        if (slot.equals(SHARED)) throw new IllegalArgumentException("the shared session stays");
        moved.values().remove(slot);
        removed.add(slot);
    }

    void gone(String slot) {
        removed.remove(slot);
    }

    Map<String, String> moved() {
        return new TreeMap<>(moved);
    }

    Set<String> removed() {
        return new TreeSet<>(removed);
    }

    static List<String> sites(Collection<String> hosts) {
        Set<String> all = new HashSet<>();
        for (String h : hosts) all.add((h.startsWith(".") ? h.substring(1) : h).toLowerCase(java.util.Locale.ROOT));
        all.remove("");
        List<String> out = new ArrayList<>();
        for (String h : new TreeSet<>(all)) {
            boolean under = false;
            for (int i = h.indexOf('.'); i >= 0 && !under; i = h.indexOf('.', i + 1)) under = all.contains(h.substring(i + 1));
            if (!under) out.add(h);
        }
        return out;
    }
}
