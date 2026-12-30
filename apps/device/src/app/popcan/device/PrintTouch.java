package app.popcan.device;

import java.util.ArrayList;
import java.util.List;
import java.util.Set;

/** Whether somebody did something on a display shortly before a page there prints: each time counts for one print. */
final class PrintTouch {
    static final long WITHIN_MS = 60_000;
    static final int MANY = 4;
    private static final Set<String> ACTS = Set.of("ui.global", "display.launch", "apps.launch", "browser.open", "notifications.open", "notifications.action",
            "ime.commit", "ime.compose", "ime.delete", "ime.key", "ime.action", "input.tap", "input.swipe", "input.touch", "input.key");
    private static final Set<String> NOTHING_DONE = Set.of("bad_params", "not_found", "no_editor", "excluded");

    static final class Act {
        private final Set<Integer> displays;
        private final long at;

        private Act(Set<Integer> displays, long at) {
            this.displays = displays;
            this.at = at;
        }
    }

    private final List<Act> acts = new ArrayList<>();

    static boolean acts(String method) {
        return ACTS.contains(method);
    }

    /** A finger or a key that only goes on or ends was counted when it went down. */
    static boolean begins(String method, String action, List<String> events) {
        return method.equals("input.touch") ? events.contains("down") : !method.endsWith(".key") || !"up".equals(action);
    }

    static boolean nothingDone(String code) {
        return NOTHING_DONE.contains(code);
    }

    synchronized Act note(Set<Integer> displays, long now) {
        acts.removeIf(a -> now - a.at > WITHIN_MS);
        Act first = null;
        int alike = 0;
        for (Act a : acts) {
            if (!a.displays.equals(displays)) continue;
            if (first == null) first = a;
            alike++;
        }
        if (alike >= MANY) acts.remove(first);
        Act act = new Act(displays, now);
        acts.add(act);
        return act;
    }

    synchronized void undo(Act act) {
        acts.remove(act);
    }

    synchronized boolean pay(int display, long now) {
        acts.removeIf(a -> now - a.at > WITHIN_MS);
        for (Act a : acts) if (a.displays.contains(display)) return acts.remove(a);
        return false;
    }
}
