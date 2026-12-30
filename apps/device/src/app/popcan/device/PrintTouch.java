package app.popcan.device;

import java.util.HashMap;
import java.util.Map;
import java.util.Set;

/** Whether somebody did something on a display shortly before a page there prints: each time counts for one print. */
final class PrintTouch {
    static final long WITHIN_MS = 60_000;
    static final int ANYWHERE = -1;
    private static final Set<String> ACTS = Set.of("ui.act", "ui.global", "ui.scrollTo", "display.launch", "apps.launch", "browser.open", "web.navigate",
            "notifications.open", "notifications.action", "ime.commit", "ime.key", "ime.action", "ime.text");
    private final Map<Integer, Long> last = new HashMap<>();

    static boolean acts(String method) {
        return method.startsWith("input.") || ACTS.contains(method);
    }

    static int display(String method, Integer display) {
        return display != null && display >= 0 ? display : method.startsWith("input.") ? 0 : ANYWHERE;
    }

    synchronized void note(int display, long now) {
        last.values().removeIf(at -> now - at > WITHIN_MS);
        last.put(display, now);
    }

    synchronized boolean pay(int display, long now) {
        Long here = last.remove(display), anywhere = last.remove(ANYWHERE);
        return here != null && now - here <= WITHIN_MS || anywhere != null && now - anywhere <= WITHIN_MS;
    }
}
