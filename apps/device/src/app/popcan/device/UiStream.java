package app.popcan.device;

import android.app.Notification;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.SystemClock;
import android.view.View;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityWindowInfo;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;
import org.json.JSONArray;
import org.json.JSONObject;

final class UiStream {
    private static final int MAX_NODES = 5000;
    private static final int MAX_TEXT = 2000;
    private static final int MAX_LIVE = 256;
    private static final int CONTENT = AccessibilityEvent.CONTENT_CHANGE_TYPE_TEXT | AccessibilityEvent.CONTENT_CHANGE_TYPE_CONTENT_DESCRIPTION
            | AccessibilityEvent.CONTENT_CHANGE_TYPE_STATE_DESCRIPTION | AccessibilityEvent.CONTENT_CHANGE_TYPE_SUBTREE;
    private static final int PANE = AccessibilityEvent.CONTENT_CHANGE_TYPE_PANE_TITLE | AccessibilityEvent.CONTENT_CHANGE_TYPE_PANE_APPEARED
            | AccessibilityEvent.CONTENT_CHANGE_TYPE_PANE_DISAPPEARED;

    private static final class Sub {
        final int display;
        int throttle;
        long seq;
        boolean timer;
        Map<String, String> last;
        String lastWindows;
        Map<String, AccessibilityNodeInfo> nodes = new HashMap<>();
        final Map<String, JSONObject> scrolled = new LinkedHashMap<>();
        final Map<String, String> live = new HashMap<>();
        final EmptyPage page = new EmptyPage();
        boolean anew;

        Sub(int display, int throttle) {
            this.display = display;
            this.throttle = throttle;
        }
    }

    private static final Map<Integer, Sub> subs = new TreeMap<>();
    private static final UiLease lease = new UiLease();
    private static final Runnable expiry = UiStream::expire;
    private static Handler handler;
    private static String paused;

    private UiStream() {}

    private static synchronized Handler handler() {
        if (handler == null) {
            HandlerThread t = new HandlerThread("popcan-ui-stream");
            t.start();
            handler = new Handler(t.getLooper());
        }
        return handler;
    }

    static JSONObject subscribe(JSONObject p) throws Exception {
        if (!p.has("display") || p.optInt("display", -1) < 0) throw new Server.Failure("bad_params", "display: a display id");
        int display = p.getInt("display");
        boolean on = p.optBoolean("on", true);
        boolean renew = on && p.optBoolean("renew", false);
        JSONObject r = new JSONObject();
        synchronized (UiStream.class) {
            if (on && Reach.off()) throw Reach.offFailure();
            Sub s = subs.get(display);
            if (renew && s != null) {
                if (p.has("throttleMs")) s.throttle = UiDiff.throttle(p.optInt("throttleMs", 0));
                lease.renew(display, SystemClock.uptimeMillis());
            } else if (on) {
                s = new Sub(display, UiDiff.throttle(p.optInt("throttleMs", 0)));
                subs.put(display, s);
                lease.renew(display, SystemClock.uptimeMillis());
                schedule(s, 0);
            } else {
                subs.remove(display);
                lease.drop(display);
            }
            armExpiry();
            r.put("displays", new JSONArray(subs.keySet()));
            if (on) r.put("throttleMs", s.throttle).put("leaseMs", UiLease.LEASE_MS);
            if (paused != null) r.put("paused", pause(paused));
        }
        Ui.holdChanged(false);
        return r;
    }

    private static void armExpiry() {
        Handler h = handler();
        h.removeCallbacks(expiry);
        long next = lease.next();
        if (next >= 0) h.postAtTime(expiry, next);
    }

    private static void expire() {
        boolean dropped;
        synchronized (UiStream.class) {
            List<Integer> gone = lease.expire(SystemClock.uptimeMillis());
            for (int d : gone) subs.remove(d);
            dropped = !gone.isEmpty();
            armExpiry();
        }
        if (dropped) Ui.holdChanged(true);
    }

    static synchronized boolean holds() {
        return !subs.isEmpty() && paused == null;
    }

    static void off() {
        List<JSONObject> out = new ArrayList<>();
        synchronized (UiStream.class) {
            for (Sub s : subs.values()) {
                try {
                    out.add(empty(s, new JSONObject().put("reason", "off")));
                } catch (Exception ignored) {
                }
            }
            subs.clear();
            lease.clear();
            armExpiry();
        }
        for (JSONObject o : out) Server.emit("ui.snapshot", o);
    }

    private static JSONObject empty(Sub s, JSONObject paused) throws Exception {
        return new JSONObject().put("display", s.display).put("seq", ++s.seq).put("windows", new JSONArray()).put("nodes", new JSONArray())
                .put("truncated", false).put("paused", paused);
    }

    static AccessibilityNodeInfo lookup(String id) {
        synchronized (UiStream.class) {
            for (Sub s : subs.values()) {
                AccessibilityNodeInfo n = s.nodes.get(id);
                if (n != null) return n;
            }
        }
        return null;
    }

    private static JSONObject pause(String pkg) throws Exception {
        return new JSONObject().put("reason", "excluded").put("package", pkg);
    }

    static void excludedChanged(String pkg) {
        List<JSONObject> out = new ArrayList<>();
        synchronized (UiStream.class) {
            paused = pkg;
            for (Sub s : subs.values()) {
                s.last = null;
                s.lastWindows = null;
                s.nodes = new HashMap<>();
                s.scrolled.clear();
                if (pkg == null) {
                    schedule(s, 0);
                    continue;
                }
                try {
                    out.add(empty(s, pause(pkg)));
                } catch (Exception ignored) {
                }
            }
        }
        for (JSONObject o : out) Server.emit("ui.snapshot", o);
        Ui.holdChanged(false);
    }

    private static void schedule(Sub s, long delay) {
        if (s.timer) return;
        s.timer = true;
        handler().postDelayed(() -> flush(s), delay);
    }

    private static Sub sub(int display) {
        synchronized (UiStream.class) {
            Sub s = subs.get(display);
            return s == null || paused != null ? null : s;
        }
    }

    static void onEvent(AccessibilityEvent e) {
        int display = e.getDisplayId();
        Sub s = sub(display);
        if (s == null) return;
        try {
            int t = e.getEventType();
            switch (t) {
                case AccessibilityEvent.TYPE_ANNOUNCEMENT:
                    announce(display, "announcement", "assertive", e, null, text(e));
                    break;
                case AccessibilityEvent.TYPE_NOTIFICATION_STATE_CHANGED:
                    if (!(e.getParcelableData() instanceof Notification)) announce(display, "toast", "polite", e, null, text(e));
                    break;
                case AccessibilityEvent.TYPE_VIEW_FOCUSED:
                    focus(display, "input", e);
                    break;
                case AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUSED:
                    focus(display, "accessibility", e);
                    break;
                case AccessibilityEvent.TYPE_VIEW_SCROLLED:
                    scrolled(s, e);
                    break;
                case AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED:
                case AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED:
                    int types = e.getContentChangeTypes();
                    if ((types & PANE) != 0) pane(display, e, types);
                    if (t == AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED && ((types & CONTENT) != 0 || types == 0)) live(s, e);
                    break;
                default:
                    break;
            }
        } catch (Exception ignored) {
        }
        if (dirties(e.getEventType())) {
            Hwc.boost(display);
            synchronized (UiStream.class) {
                if (subs.get(display) == s) schedule(s, s.throttle);
            }
        }
    }

    private static boolean dirties(int t) {
        switch (t) {
            case AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED:
            case AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED:
            case AccessibilityEvent.TYPE_WINDOWS_CHANGED:
            case AccessibilityEvent.TYPE_VIEW_TEXT_CHANGED:
            case AccessibilityEvent.TYPE_VIEW_TEXT_SELECTION_CHANGED:
            case AccessibilityEvent.TYPE_VIEW_SELECTED:
            case AccessibilityEvent.TYPE_VIEW_FOCUSED:
            case AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUSED:
            case AccessibilityEvent.TYPE_VIEW_ACCESSIBILITY_FOCUS_CLEARED:
            case AccessibilityEvent.TYPE_VIEW_SCROLLED:
                return true;
            default:
                return false;
        }
    }

    private static String clip(String s) {
        if (s == null) return "";
        s = s.trim();
        return s.length() > MAX_TEXT ? s.substring(0, MAX_TEXT) : s;
    }

    private static String text(AccessibilityEvent e) {
        StringBuilder b = new StringBuilder();
        for (CharSequence c : e.getText()) {
            if (c == null || c.length() == 0) continue;
            if (b.length() > 0) b.append(' ');
            b.append(c);
            if (b.length() > MAX_TEXT) break;
        }
        if (b.length() == 0 && e.getContentDescription() != null) b.append(e.getContentDescription());
        return clip(b.toString());
    }

    private static void announce(int display, String kind, String politeness, AccessibilityEvent e, String nodeId, String text) throws Exception {
        if (text.isEmpty()) return;
        JSONObject o = new JSONObject().put("display", display).put("kind", kind).put("politeness", politeness).put("text", text);
        if (e.getWindowId() >= 0) o.put("windowId", e.getWindowId());
        if (nodeId != null) o.put("nodeId", nodeId);
        if (e.getPackageName() != null) o.put("package", e.getPackageName().toString());
        Server.emit("ui.announce", o);
    }

    private static void focus(int display, String kind, AccessibilityEvent e) throws Exception {
        AccessibilityNodeInfo n = e.getSource();
        if (n == null) return;
        String id = Ui.nodeId(n);
        Server.emit("ui.focus", new JSONObject().put("display", display).put("kind", kind).put("windowId", e.getWindowId()).put("nodeId", id)
                .put("node", Ui.describe(n, null, id, display)));
    }

    private static void scrolled(Sub s, AccessibilityEvent e) throws Exception {
        AccessibilityNodeInfo n = e.getSource();
        if (n == null) return;
        String id = Ui.nodeId(n);
        JSONObject o = new JSONObject().put("display", s.display).put("windowId", e.getWindowId()).put("nodeId", id)
                .put("scrollX", e.getScrollX()).put("scrollY", e.getScrollY()).put("deltaX", e.getScrollDeltaX()).put("deltaY", e.getScrollDeltaY());
        if (e.getItemCount() >= 0) o.put("itemCount", e.getItemCount());
        if (e.getFromIndex() >= 0) o.put("from", e.getFromIndex());
        if (e.getToIndex() >= 0) o.put("to", e.getToIndex());
        synchronized (UiStream.class) {
            s.scrolled.put(id, o);
        }
    }

    private static void pane(int display, AccessibilityEvent e, int types) throws Exception {
        AccessibilityNodeInfo n = e.getSource();
        String change = (types & AccessibilityEvent.CONTENT_CHANGE_TYPE_PANE_DISAPPEARED) != 0 ? "disappeared"
                : (types & AccessibilityEvent.CONTENT_CHANGE_TYPE_PANE_APPEARED) != 0 ? "appeared" : "title";
        CharSequence title = n == null ? null : n.getPaneTitle();
        if (title == null || title.length() == 0) title = text(e);
        JSONObject o = new JSONObject().put("display", display).put("windowId", e.getWindowId()).put("change", change).put("title", clip(String.valueOf(title)));
        if (n != null) o.put("nodeId", Ui.nodeId(n));
        if (e.getPackageName() != null) o.put("package", e.getPackageName().toString());
        Server.emit("ui.paneTitle", o);
    }

    private static void live(Sub s, AccessibilityEvent e) throws Exception {
        AccessibilityNodeInfo n = e.getSource();
        if (n == null) return;
        AccessibilityNodeInfo region = n;
        for (int i = 0; region != null && region.getLiveRegion() == View.ACCESSIBILITY_LIVE_REGION_NONE && i < 8; i++) region = region.getParent();
        if (region == null || region.getLiveRegion() == View.ACCESSIBILITY_LIVE_REGION_NONE) return;
        String id = Ui.nodeId(region);
        StringBuilder b = new StringBuilder();
        spoken(region, b, new int[] {64});
        String text = clip(b.toString());
        synchronized (UiStream.class) {
            if (text.equals(s.live.get(id))) return;
            if (s.live.size() >= MAX_LIVE) s.live.clear();
            s.live.put(id, text);
        }
        announce(s.display, "liveRegion", region.getLiveRegion() == View.ACCESSIBILITY_LIVE_REGION_ASSERTIVE ? "assertive" : "polite", e, id, text);
    }

    private static void spoken(AccessibilityNodeInfo n, StringBuilder b, int[] budget) {
        if (budget[0]-- <= 0 || b.length() > MAX_TEXT || !n.isVisibleToUser()) return;
        String own = n.isPassword() ? "" : Ui.name(n);
        if (n.getStateDescription() != null && n.getStateDescription().length() > 0) own = (own + " " + n.getStateDescription()).trim();
        if (!own.isEmpty()) {
            if (b.length() > 0) b.append(' ');
            b.append(own);
        }
        if (n.getContentDescription() != null && n.getContentDescription().length() > 0) return;
        for (int i = 0; i < n.getChildCount(); i++) {
            AccessibilityNodeInfo c = n.getChild(i);
            if (c != null) spoken(c, b, budget);
        }
    }

    private static void flush(Sub s) {
        synchronized (UiStream.class) {
            s.timer = false;
            if (subs.get(s.display) != s || paused != null) return;
        }
        LinkedHashMap<String, JSONObject> nodes = new LinkedHashMap<>();
        Map<String, AccessibilityNodeInfo> live = new HashMap<>();
        JSONArray windows = new JSONArray();
        int[] budget = {MAX_NODES};
        if (s.anew) Ui.clearCache();
        s.anew = false;
        try {
            Ui.reading(() -> {
                boolean empty = false;
                long start = SystemClock.uptimeMillis();
                for (AccessibilityWindowInfo w : Ui.windowsOn(s.display)) {
                    windows.put(Ui.window(w));
                    AccessibilityNodeInfo root = w.getRoot();
                    if (root == null) continue;
                    Ui.Walk k = new Ui.Walk(w.getId(), s.display);
                    walk(root, k.id(root, null, 0), null, k, budget, nodes, live);
                    empty |= k.empty;
                }
                Ui.readAll(s.display, start);
                lookAgain(s, empty);
                return null;
            });
        } catch (Exception e) {
            return;
        }
        Map<String, String> now = new LinkedHashMap<>();
        for (Map.Entry<String, JSONObject> e : nodes.entrySet()) now.put(e.getKey(), e.getValue().toString());
        String ws = windows.toString();
        List<JSONObject> scrolls;
        JSONObject out;
        String name;
        try {
            synchronized (UiStream.class) {
                if (subs.get(s.display) != s || paused != null) return;
                scrolls = new ArrayList<>(s.scrolled.values());
                s.scrolled.clear();
                UiDiff d = s.last == null ? null : UiDiff.of(s.last, now);
                boolean truncated = budget[0] <= 0;
                if (d == null || d.largerThanSnapshot(now.size())) {
                    name = "ui.snapshot";
                    out = new JSONObject().put("display", s.display).put("seq", ++s.seq).put("windows", windows)
                            .put("nodes", new JSONArray(nodes.values())).put("truncated", truncated);
                } else if (d.empty() && ws.equals(s.lastWindows)) {
                    name = null;
                    out = null;
                } else {
                    name = "ui.delta";
                    out = new JSONObject().put("display", s.display).put("seq", ++s.seq);
                    if (!ws.equals(s.lastWindows)) out.put("windows", windows);
                    JSONArray added = new JSONArray(), changed = new JSONArray();
                    for (String id : d.added) added.put(nodes.get(id));
                    for (String id : d.changed) changed.put(nodes.get(id));
                    out.put("added", added).put("removed", new JSONArray(d.removed)).put("changed", changed).put("truncated", truncated);
                }
                s.last = now;
                s.lastWindows = ws;
                s.nodes = live;
            }
        } catch (Exception e) {
            return;
        }
        for (JSONObject o : scrolls) Server.emit("ui.scrolled", o);
        if (name != null) Server.emit(name, out);
    }

    private static void lookAgain(Sub s, boolean empty) {
        long wait = s.page.next(empty, empty && Ui.firstWeb(), SystemClock.uptimeMillis());
        if (wait < 0) return;
        Hwc.boost(s.display);
        s.anew = true;
        synchronized (UiStream.class) {
            if (subs.get(s.display) == s) schedule(s, wait);
        }
    }

    private static void walk(AccessibilityNodeInfo n, String id, String parent, Ui.Walk k, int[] budget, Map<String, JSONObject> out,
            Map<String, AccessibilityNodeInfo> live) throws Exception {
        if (budget[0]-- <= 0) return;
        k.empty |= Ui.emptyWeb(n);
        List<AccessibilityNodeInfo> cs = new ArrayList<>();
        List<String> ids = k.kids(n, id, cs, null);
        JSONObject o = Ui.describe(n, null, id, k.display).put("windowId", k.windowId);
        if (parent != null) o.put("parent", parent);
        if (!ids.isEmpty()) o.put("childIds", new JSONArray(ids));
        out.put(id, o);
        live.put(id, n);
        for (int i = 0; i < cs.size(); i++) walk(cs.get(i), ids.get(i), id, k, budget, out, live);
    }
}
