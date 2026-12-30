package app.popcan.device;

import android.accessibilityservice.AccessibilityService;
import android.accessibilityservice.AccessibilityServiceInfo;
import android.app.ActivityManager;
import android.app.UiAutomation;
import android.content.ComponentName;
import android.content.ContentResolver;
import android.graphics.Bitmap;
import android.content.Context;
import android.graphics.Point;
import android.graphics.Rect;
import android.graphics.Region;
import android.hardware.display.DisplayManager;
import android.os.Bundle;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.IBinder;
import android.os.ParcelFileDescriptor;
import android.os.SystemClock;
import android.provider.Settings;
import android.util.Base64;
import android.util.SparseArray;
import android.view.Display;
import android.view.KeyEvent;
import android.view.View;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityWindowInfo;
import java.io.ByteArrayOutputStream;
import java.io.FileInputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import org.json.JSONArray;
import org.json.JSONObject;

final class Ui {
    private static final long SETTLE_MS = 1500;
    private static final int MAX_NODES = 5000;
    private static final int MAX_MATCHES = 50;
    private static final int MAX_ANCHORS = 200;
    private static final long HEARD_MS = 3000;
    private static final int HEARD_LOOKS = 2;
    private static final String CLICKABLE_SCORE = "AccessibilityNodeInfo.clickableScore";
    private static final String[] DIRECTIONS = {"near", "above", "below", "leftOf", "rightOf"};

    private static Context context;
    private static Handler handler;
    private static UiAutomation automation;
    private static final int EVERY_DISPLAY = -1;
    private static final UiLease watches = new UiLease();
    private static final Runnable watchesEnd = Ui::expireWatches;
    private static final Runnable idle = Ui::disconnectIfIdle;
    private static final java.util.Map<Integer, JSONObject> pendingChanges = new java.util.HashMap<>();
    private static final java.util.Map<Integer, Runnable> changeTimers = new java.util.HashMap<>();
    private static volatile boolean web;
    private static volatile long emptyUntil;
    private static final Scrolls scrolls = new Scrolls();
    private static final CacheAge cacheAge = new CacheAge();
    private static int reads;
    private static boolean disconnectAfterRead, leaveListAfterRead;
    private static int cuts;
    private static Object heardBy;
    private static final java.util.Set<Integer> heardOn = new java.util.HashSet<>();

    private Ui() {}

    static void start(Context c) {
        context = c;
        HandlerThread t = new HandlerThread("popcan-ui");
        t.start();
        handler = new Handler(t.getLooper());
        setWeb(false);
    }

    private static void setWeb(boolean on) {
        enable(new ComponentName(context, WebAccessibility.class), on);
        web = on;
        if (on && !held()) armIdle();
    }

    private static void armIdle() {
        handler.removeCallbacks(idle);
        handler.postDelayed(idle, ReachPolicy.idleMs(web, Reach.excludedForeground() != null));
    }

    static synchronized void enable(ComponentName component, boolean on) {
        String me = component.flattenToString();
        ContentResolver cr = context.getContentResolver();
        String current = Settings.Secure.getString(cr, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES);
        StringBuilder next = new StringBuilder();
        if (current != null) {
            for (String s : current.split(":")) {
                if (s.isEmpty() || s.equals(me)) continue;
                if (next.length() > 0) next.append(':');
                next.append(s);
            }
        }
        boolean others = next.length() > 0;
        if (on) next.append(others ? ":" : "").append(me);
        String value = next.toString();
        if (!value.equals(current == null ? "" : current)) {
            Settings.Secure.putString(cr, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES, value);
            if (on) Settings.Secure.putInt(cr, Settings.Secure.ACCESSIBILITY_ENABLED, 1);
        }
    }

    static boolean emptyWeb(AccessibilityNodeInfo n) {
        if (n.getChildCount() != 0) return false;
        CharSequence c = n.getClassName();
        CharSequence d = n.getContentDescription();
        return (c != null && "android.webkit.WebView".contentEquals(c)) || (d != null && "Web View".contentEquals(d));
    }

    static synchronized boolean firstWeb() {
        if (web || Reach.bridge() != null || Reach.off()) return false;
        setWeb(true);
        return true;
    }

    private static void sawNode(AccessibilityNodeInfo n) throws Exception {
        Agents.element(n);
        if (!emptyWeb(n)) return;
        boolean first = firstWeb();
        if (!first && SystemClock.uptimeMillis() < emptyUntil) return;
        long until = SystemClock.uptimeMillis() + (first ? EmptyPage.FIRST_MS : EmptyPage.WAIT_MS);
        int display = displayOf(n);
        do {
            Hwc.boost(display);
            SystemClock.sleep(200);
            clearCache();
        } while (!Reach.off() && SystemClock.uptimeMillis() < until && (!n.refresh() || n.getChildCount() == 0));
        emptyUntil = n.getChildCount() == 0 ? SystemClock.uptimeMillis() + EmptyPage.QUIET_MS : 0;
    }

    private static synchronized UiAutomation ui() throws Exception {
        if (Reach.off()) throw Reach.offFailure();
        handler.removeCallbacks(idle);
        if (!held()) armIdle();
        if (automation != null) return automation;
        Class<?> iconn = Class.forName("android.app.IUiAutomationConnection");
        Object conn = Class.forName("android.app.UiAutomationConnection").getConstructor().newInstance();
        UiAutomation u = UiAutomation.class.getConstructor(Context.class, iconn).newInstance(context, conn);
        int flags = UiAutomation.FLAG_DONT_SUPPRESS_ACCESSIBILITY_SERVICES;
        try {
            UiAutomation.class.getMethod("connectWithTimeout", int.class, long.class).invoke(u, flags, 5000L);
        } catch (NoSuchMethodException e) {
            UiAutomation.class.getMethod("connect", int.class).invoke(u, flags);
        }
        AccessibilityServiceInfo info = u.getServiceInfo();
        info.flags |= AccessibilityServiceInfo.FLAG_RETRIEVE_INTERACTIVE_WINDOWS | AccessibilityServiceInfo.FLAG_REPORT_VIEW_IDS
                | AccessibilityServiceInfo.FLAG_INCLUDE_NOT_IMPORTANT_VIEWS;
        info.eventTypes = AccessibilityEvent.TYPES_ALL_MASK;
        u.setServiceInfo(info);
        u.setOnAccessibilityEventListener(e -> onEvent(e, false));
        listening();
        long until = SystemClock.uptimeMillis() + 3000;
        List<Integer> seen = mainWindows(u);
        for (List<Integer> before = List.of(); !Reach.off() && (seen.isEmpty() || !seen.equals(before)) && SystemClock.uptimeMillis() < until; seen = mainWindows(u)) {
            before = seen;
            SystemClock.sleep(50);
        }
        automation = u;
        return u;
    }

    private static List<Integer> mainWindows(UiAutomation u) {
        List<Integer> ids = new ArrayList<>();
        List<AccessibilityWindowInfo> main = u.getWindowsOnAllDisplays().get(Display.DEFAULT_DISPLAY);
        if (main != null) for (AccessibilityWindowInfo w : main) ids.add(w.getId());
        return ids;
    }

    // A page nobody watches is not laid out again after a scroll, and Chromium does not report every move, so positions
    // are asked for anew once the page has caught up and stands still (DECISIONS 122).
    private static void fresh(int display) throws Exception {
        if (!Screenshots.rendersWeb()) return;
        if (Reach.bridge() == null) ui();
        if (Hwc.idle(display)) Hwc.wake(display);
        still(display);
        clearCache();
    }

    private static void still(int display) {
        long until = SystemClock.uptimeMillis() + SETTLE_MS;
        for (long now; (now = SystemClock.uptimeMillis()) < until && !scrolls.still(display, now); SystemClock.sleep(50)) Hwc.boost(display);
    }

    static void listening() {
        scrolls.hear(SystemClock.uptimeMillis());
    }

    static void dragged(int display) {
        scrolls.dragged(display, SystemClock.uptimeMillis());
    }

    private static JSONObject moving(JSONObject r, int display, long start) throws Exception {
        return scrolls.moving(display, start) ? r.put("moving", true) : r;
    }

    private static void pause(int display, long ms) {
        endRead();
        try {
            Hwc.boost(display);
            SystemClock.sleep(ms);
        } finally {
            beginRead();
        }
    }

    // Events empty Android's cache, but an app that draws its own elements may send none, and one that comes while its
    // window is being read is lost (DECISIONS 148).
    private static synchronized void dropOldCache(int display) {
        if (cacheAge.old(display, SystemClock.uptimeMillis())) clearCache();
    }

    static synchronized void readAll(int display, long start) {
        cacheAge.read(display, start, SystemClock.uptimeMillis());
    }

    static synchronized void clearCache() {
        cacheAge.emptied(SystemClock.uptimeMillis());
        ReachService r = Reach.bridge();
        if (r != null) r.clearCache();
        if (automation == null) return;
        try {
            UiAutomation.class.getMethod("clearCache").invoke(automation);
        } catch (Exception e) {
            try {
                UiAutomation.class.getMethod("disconnect").invoke(automation);
            } catch (Exception ignored) {
            }
            automation = null;
        }
    }

    private static synchronized boolean held() {
        return Reach.excludedForeground() == null && !Reach.off() && (watches.next() >= 0 || UiStream.holds() && Reach.bridge() == null);
    }

    static void holdChanged(boolean released) {
        if (handler == null) return;
        handler.post(() -> {
            if (held()) {
                try {
                    ui();
                } catch (Exception ignored) {
                }
            } else {
                if (released || Reach.excludedForeground() != null) disconnectIfIdle();
                else if (!handler.hasCallbacks(idle)) armIdle();
            }
        });
    }

    interface Read<T> {
        T run() throws Exception;
    }

    static <T> T reading(Read<T> read) throws Exception {
        int before = beginRead();
        try {
            T r = read.run();
            if (cut(before)) throw Reach.offFailure();
            return r;
        } catch (Exception e) {
            throw cut(before) ? Reach.offFailure() : e;
        } finally {
            endRead();
        }
    }

    private static synchronized int beginRead() {
        reads++;
        return cuts;
    }

    private static synchronized boolean cut(int before) {
        return cuts != before || Reach.off();
    }

    static synchronized void service(boolean on) {
        leaveListAfterRead = !on && reads > 0 && !Reach.off();
        if (leaveListAfterRead) return;
        if (on) enable(Reach.component(), true);
        Reach.listed(on);
        if (!on) enable(Reach.component(), false);
    }

    private static synchronized void endRead() {
        if (--reads > 0) return;
        if (leaveListAfterRead) service(false);
        if (!disconnectAfterRead) return;
        disconnectAfterRead = false;
        disconnectIfIdle();
    }

    private static synchronized void disconnectIfIdle() {
        if (held()) return;
        if (reads > 0) {
            disconnectAfterRead = true;
            return;
        }
        letGo();
    }

    private static synchronized void letGo() {
        if (automation != null) {
            try {
                UiAutomation.class.getMethod("disconnect").invoke(automation);
            } catch (Exception ignored) {
            }
            automation = null;
        }
        if (web) setWeb(false);
    }

    static void off() {
        UiStream.off();
        synchronized (Ui.class) {
            cuts++;
            watches.clear();
            armWatches();
            handler.removeCallbacks(idle);
            letGo();
        }
    }

    static JSONObject watch(JSONObject p) throws Exception {
        boolean on = p.optBoolean("on", true);
        boolean one = p.has("display");
        int display = p.optInt("display", -1);
        if (one && display < 0) throw new Server.Failure("bad_params", "display must be a display id");
        JSONObject r = new JSONObject();
        synchronized (Ui.class) {
            if (on) {
                if (Reach.off()) throw Reach.offFailure();
                watches.renew(one ? display : EVERY_DISPLAY, SystemClock.uptimeMillis());
            } else if (!one) {
                watches.clear();
            } else {
                if (watches.has(EVERY_DISPLAY)) throw new Server.Failure("bad_params", "every display is watched; turn it off without display or watch displays one by one");
                watches.drop(display);
            }
            armWatches();
            if (on) r.put("leaseMs", UiLease.LEASE_MS);
            on = watches.next() >= 0;
            r.put("watching", on);
            if (on && !watches.has(EVERY_DISPLAY)) r.put("displays", new JSONArray(watches.displays()));
        }
        if (!on) holdChanged(true);
        else if (Reach.excludedForeground() == null) ui();
        return r;
    }

    private static void armWatches() {
        handler.removeCallbacks(watchesEnd);
        long next = watches.next();
        if (next >= 0) handler.postAtTime(watchesEnd, next);
    }

    private static void expireWatches() {
        synchronized (Ui.class) {
            watches.expire(SystemClock.uptimeMillis());
            armWatches();
        }
        holdChanged(true);
    }

    private static boolean watched(int display) {
        return watches.has(EVERY_DISPLAY) || watches.has(display);
    }

    static void onEvent(AccessibilityEvent e, boolean reach) {
        if (handler == null || reach == (Reach.bridge() == null)) return;
        if (e.getEventType() == AccessibilityEvent.TYPE_VIEW_SCROLLED) scrolled(e);
        AccessibilityEvent copy = new AccessibilityEvent(e);
        handler.post(() -> handle(copy));
    }

    private static void scrolled(AccessibilityEvent e) {
        long now = SystemClock.uptimeMillis();
        CharSequence c = e.getClassName();
        if (c != null && "android.webkit.WebView".contentEquals(c)) {
            scrolls.page(e.getDisplayId(), e.getScrollX(), e.getScrollY(), e.getMaxScrollX(), e.getMaxScrollY(), now);
        } else {
            scrolls.scrolled(e.getDisplayId(), now);
        }
    }

    private static void handle(AccessibilityEvent e) {
        int t = e.getEventType();
        if (t == AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED || t == AccessibilityEvent.TYPE_WINDOWS_CHANGED) Reach.foregroundMayHaveChanged();
        UiStream.onEvent(e);
        changed(e);
    }

    private static void changed(AccessibilityEvent e) {
        int t = e.getEventType();
        if (t != AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED && t != AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED
                && t != AccessibilityEvent.TYPE_WINDOWS_CHANGED && t != AccessibilityEvent.TYPE_VIEW_TEXT_CHANGED) {
            return;
        }
        int display = e.getDisplayId();
        try {
            JSONObject d = new JSONObject().put("display", display).put("windowId", e.getWindowId())
                    .put("kind", t == AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED || t == AccessibilityEvent.TYPE_WINDOWS_CHANGED ? "window" : "content");
            if (e.getPackageName() != null) d.put("package", e.getPackageName().toString());
            synchronized (Ui.class) {
                if (!watched(display)) return;
                JSONObject pending = pendingChanges.get(display);
                if (pending == null || "content".equals(pending.optString("kind"))) pendingChanges.put(display, d);
                if (changeTimers.containsKey(display)) return;
                Runnable timer = () -> emitChanged(display);
                changeTimers.put(display, timer);
                handler.postDelayed(timer, 300);
            }
        } catch (Exception ignored) {
        }
    }

    private static void emitChanged(int display) {
        JSONObject d;
        synchronized (Ui.class) {
            d = pendingChanges.remove(display);
            changeTimers.remove(display);
            if (!watched(display)) d = null;
        }
        if (d != null) Server.emit("ui.changed", d);
    }

    // Apps hear one after another that somebody reads the screen, and before that that the reader before has gone. Until
    // then Android leaves an app's window out of the list, or lists it under a number that is about to end (DECISIONS 170).
    private static SparseArray<List<AccessibilityWindowInfo>> allWindows(int display) throws Exception {
        dropOldCache(display);
        long until = SystemClock.uptimeMillis() + HEARD_MS;
        List<Integer> before = null;
        for (int same = 0;;) {
            ReachService s = Reach.bridge();
            UiAutomation u = s == null ? ui() : null;
            SparseArray<List<AccessibilityWindowInfo>> all = s != null ? s.getWindowsOnAllDisplays() : u.getWindowsOnAllDisplays();
            Object reader = s != null ? s : u;
            if (all.size() > 0 && heard(reader, display, false)) return all;
            long looked = SystemClock.uptimeMillis();
            List<Integer> ids = answering(all, display);
            if (ids != null) until += SystemClock.uptimeMillis() - looked;
            same = ids != null && ids.equals(before) ? same + 1 : 0;
            before = ids;
            if (same == HEARD_LOOKS || SystemClock.uptimeMillis() >= until) {
                heard(reader, display, true);
                return all;
            }
            if (same == 0) SystemClock.sleep(50);
            clearCache();
        }
    }

    private static synchronized boolean heard(Object reader, int display, boolean now) {
        if (reader != heardBy) {
            heardBy = reader;
            heardOn.clear();
        }
        return now ? heardOn.add(display) : heardOn.contains(display);
    }

    /** The windows of a display (of all, when negative), or null while an app that shows something there is missing or silent. */
    private static List<Integer> answering(SparseArray<List<AccessibilityWindowInfo>> all, int display) throws Exception {
        List<Integer> ids = new ArrayList<>();
        for (int i = 0; i < all.size(); i++) {
            if (!asked(all.keyAt(i), display)) continue;
            for (AccessibilityWindowInfo w : all.valueAt(i)) {
                if (w.getRoot() == null) return null;
                ids.add(w.getId());
            }
        }
        for (ActivityManager.RunningTaskInfo t : context.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            int on = Browser.display(t);
            if (t.isVisible() && asked(on, display) && !listed(t, on, all.get(on, List.of()))) return null;
        }
        return ids;
    }

    private static boolean asked(int id, int display) {
        return display < 0 ? !Displays.hidden(id) : id == display;
    }

    // Android leaves a window out for good when others cover it.
    private static boolean listed(ActivityManager.RunningTaskInfo t, int display, List<AccessibilityWindowInfo> windows) throws Exception {
        Display d = context.getSystemService(DisplayManager.class).getDisplay(display);
        if (d == null) return true;
        Point size = new Point();
        d.getRealSize(size);
        Region free = new Region(0, 0, size.x, size.y), taken = new Region();
        for (AccessibilityWindowInfo w : windows) {
            if ((int) AccessibilityWindowInfo.class.getMethod("getTaskId").invoke(w) == t.taskId) return true;
            w.getRegionInScreen(taken);
            free.op(taken, Region.Op.DIFFERENCE);
        }
        return free.isEmpty();
    }

    static void checkWindows(int display) throws Exception {
        reading(() -> {
            readWindows(display);
            return null;
        });
    }

    private static void readWindows(int display) throws Exception {
        for (AccessibilityWindowInfo w : windows(display < 0 ? new JSONObject() : new JSONObject().put("display", display))) {
            AccessibilityNodeInfo root = w.getRoot();
            if (root != null) Agents.element(root);
        }
    }

    static boolean scrolling(int display, long start) {
        return scrolls.moving(display, start);
    }

    /** Where a display shows what an app marks as sensitive. An app's window that can't be read counts as a whole. */
    static List<Rect> sensitiveAreas(int display) throws Exception {
        return reading(() -> readSensitiveAreas(display));
    }

    private static List<Rect> readSensitiveAreas(int display) throws Exception {
        clearCache();
        List<Rect> out = new ArrayList<>();
        List<AccessibilityNodeInfo> stack = new ArrayList<>();
        for (AccessibilityWindowInfo w : windowsOn(display)) {
            AccessibilityNodeInfo root = w.getRoot();
            if (root != null) {
                stack.add(root);
            } else if (w.getType() == AccessibilityWindowInfo.TYPE_APPLICATION) {
                Rect r = new Rect();
                w.getBoundsInScreen(r);
                out.add(r);
            }
        }
        for (int budget = MAX_NODES; !stack.isEmpty(); budget--) {
            if (budget == 0) throw new Server.Failure("rejected", "the screen has too much on it to find the fields apps mark as sensitive");
            AccessibilityNodeInfo n = stack.remove(stack.size() - 1);
            Agents.element(n);
            if (n.isAccessibilityDataSensitive()) {
                Rect r = rect(n);
                if (!r.isEmpty()) out.add(r);
                continue;
            }
            if (inPage(n)) continue;
            for (int i = 0; i < n.getChildCount(); i++) {
                AccessibilityNodeInfo c = n.getChild(i);
                if (c != null) stack.add(c);
            }
        }
        return out;
    }

    /** Whether what the element says is kept from the caller: the app marks it, or something around it, as sensitive. */
    private static boolean withheld(AccessibilityNodeInfo n) {
        if (!Agents.asking()) return false;
        for (int i = 0; n != null && i < 200; i++, n = n.getParent()) if (n.isAccessibilityDataSensitive()) return true;
        return false;
    }

    static List<AccessibilityWindowInfo> windowsOn(int display) throws Exception {
        return windows(new JSONObject().put("display", display));
    }

    private static List<AccessibilityWindowInfo> windows(JSONObject p) throws Exception {
        List<AccessibilityWindowInfo> out = new ArrayList<>();
        SparseArray<List<AccessibilityWindowInfo>> all = allWindows(p.optInt("display", -1));
        boolean one = p.has("display");
        int want = p.optInt("display", 0);
        for (int i = 0; i < all.size(); i++) {
            if (one ? all.keyAt(i) != want : Displays.hidden(all.keyAt(i))) continue;
            out.addAll(all.valueAt(i));
        }
        return out;
    }

    static JSONObject tree(JSONObject p) throws Exception {
        return reading(() -> readTree(p));
    }

    private static JSONObject readTree(JSONObject p) throws Exception {
        boolean before = web;
        fresh(p.optInt("display", -1));
        JSONObject r = treeOnce(p);
        return web && !before ? treeOnce(p) : r;
    }

    private static JSONObject treeOnce(JSONObject p) throws Exception {
        long start = SystemClock.uptimeMillis();
        boolean compact = p.optBoolean("compact", false), brief = p.optBoolean("brief", false);
        JSONArray ws = new JSONArray();
        int[] budget = {MAX_NODES};
        for (AccessibilityWindowInfo w : windows(p)) {
            AccessibilityNodeInfo root = w.getRoot();
            JSONObject o = window(w);
            if (root != null) {
                JSONArray nodes = new JSONArray();
                Walk k = new Walk(w.getId(), w.getDisplayId(), brief);
                node(root, "w" + w.getId() + ":", k.id(root, null, 0), k, compact, false, budget, nodes);
                o.put("nodes", nodes);
            }
            ws.put(o);
        }
        readAll(p.optInt("display", -1), start);
        return moving(new JSONObject().put("windows", ws).put("truncated", budget[0] <= 0), p.optInt("display", -1), start);
    }

    static final class Walk {
        final int windowId, display;
        final boolean brief;
        final java.util.Set<String> seen = new java.util.HashSet<>();
        boolean empty;

        Walk(int windowId, int display) {
            this(windowId, display, false);
        }

        Walk(int windowId, int display, boolean brief) {
            this.windowId = windowId;
            this.display = display;
            this.brief = brief;
        }

        String id(AccessibilityNodeInfo n, String parent, int ordinal) {
            if (brief) return null;
            String s = UiIds.source(windowId, sourceNodeId(n));
            if (s == null) s = UiIds.fallback(windowId, parent, UiIds.sibling(str(n.getClassName()), n.getViewIdResourceName()), ordinal);
            return UiIds.unique(s, seen);
        }

        List<String> kids(AccessibilityNodeInfo n, String id, List<AccessibilityNodeInfo> out, List<Integer> at) {
            List<String> ids = new ArrayList<>();
            java.util.Map<String, Integer> ordinals = new java.util.HashMap<>();
            for (int i = 0; i < n.getChildCount(); i++) {
                AccessibilityNodeInfo c = n.getChild(i);
                if (c == null) continue;
                String key = UiIds.sibling(str(c.getClassName()), c.getViewIdResourceName());
                int o = ordinals.merge(key, 1, Integer::sum) - 1;
                out.add(c);
                if (at != null) at.add(i);
                ids.add(id(c, id, o));
            }
            return ids;
        }
    }

    private static java.lang.reflect.Method sourceNodeId;
    private static boolean noSourceNodeId;

    private static long sourceNodeId(AccessibilityNodeInfo n) {
        if (noSourceNodeId) return -1;
        try {
            if (sourceNodeId == null) sourceNodeId = AccessibilityNodeInfo.class.getMethod("getSourceNodeId");
            return (long) sourceNodeId.invoke(n);
        } catch (Exception e) {
            noSourceNodeId = true;
            return -1;
        }
    }

    static String nodeId(AccessibilityNodeInfo n) {
        String s = UiIds.source(n.getWindowId(), sourceNodeId(n));
        if (s != null) return s;
        List<AccessibilityNodeInfo> chain = new ArrayList<>();
        for (AccessibilityNodeInfo c = n; c != null && chain.size() < 200; c = c.getParent()) chain.add(0, c);
        Walk k = new Walk(n.getWindowId(), -1);
        String id = k.id(chain.get(0), null, 0);
        for (int i = 1; i < chain.size(); i++) {
            AccessibilityNodeInfo parent = chain.get(i - 1), want = chain.get(i);
            List<AccessibilityNodeInfo> kids = new ArrayList<>();
            List<String> ids = k.kids(parent, id, kids, null);
            int at = kids.indexOf(want);
            if (at < 0) return id;
            id = ids.get(at);
        }
        return id;
    }

    static String str(CharSequence s) {
        return s == null ? null : s.toString();
    }

    static JSONObject window(AccessibilityWindowInfo w) throws Exception {
        Rect r = new Rect();
        w.getBoundsInScreen(r);
        JSONObject o = new JSONObject().put("windowId", w.getId()).put("display", w.getDisplayId()).put("type", windowType(w.getType()))
                .put("layer", w.getLayer()).put("bounds", bounds(r));
        if (w.getTitle() != null) o.put("title", w.getTitle().toString());
        if (w.isFocused()) o.put("focused", true);
        if (w.isActive()) o.put("active", true);
        AccessibilityNodeInfo root = w.getRoot();
        if (root != null && root.getPackageName() != null) o.put("package", root.getPackageName().toString());
        return o;
    }

    private static String windowType(int t) {
        switch (t) {
            case AccessibilityWindowInfo.TYPE_APPLICATION:
                return "application";
            case AccessibilityWindowInfo.TYPE_INPUT_METHOD:
                return "input_method";
            case AccessibilityWindowInfo.TYPE_SYSTEM:
                return "system";
            case AccessibilityWindowInfo.TYPE_ACCESSIBILITY_OVERLAY:
                return "accessibility_overlay";
            case AccessibilityWindowInfo.TYPE_SPLIT_SCREEN_DIVIDER:
                return "divider";
            case AccessibilityWindowInfo.TYPE_MAGNIFICATION_OVERLAY:
                return "magnification_overlay";
            default:
                return "other";
        }
    }

    private static void node(AccessibilityNodeInfo n, String path, String id, Walk k, boolean compact, boolean withheld, int[] budget, JSONArray out) throws Exception {
        if (budget[0]-- <= 0) return;
        sawNode(n);
        boolean hide = withheld || Agents.asking() && n.isAccessibilityDataSensitive();
        boolean keep = !compact || meaningful(n);
        JSONArray kids = keep ? new JSONArray() : out;
        List<AccessibilityNodeInfo> cs = new ArrayList<>();
        List<Integer> at = new ArrayList<>();
        List<String> ids = k.kids(n, id, cs, at);
        for (int i = 0; i < cs.size(); i++) {
            node(cs.get(i), path + (path.endsWith(":") ? "" : ".") + at.get(i), ids.get(i), k, compact, hide, budget, kids);
        }
        if (!keep) return;
        JSONObject o = hide ? outline(n, path, id, k.display) : describe(n, path, id, k.display, k.brief);
        if (kids.length() > 0) o.put("children", kids);
        out.put(o);
    }

    private static boolean meaningful(AccessibilityNodeInfo n) {
        return !empty(n.getText()) || !empty(n.getContentDescription()) || n.getViewIdResourceName() != null || n.isClickable()
                || n.isEditable() || n.isScrollable() || n.isCheckable() || !empty(n.getHintText());
    }

    private static boolean empty(CharSequence s) {
        return s == null || s.length() == 0;
    }

    private static JSONObject describe(AccessibilityNodeInfo n, String ref) throws Exception {
        return withheld(n) ? outline(n, ref, nodeId(n), -1) : describe(n, ref, nodeId(n), -1);
    }

    /** What an agent gets of an element whose content is withheld: that it is there, and where. */
    private static JSONObject outline(AccessibilityNodeInfo n, String ref, String id, int display) throws Exception {
        JSONObject all = describe(n, ref, id, display, true), o = new JSONObject();
        for (String k : new String[] {"ref", "nodeId", "role", "class", "id", "package", "display", "bounds", "clickable", "longClickable", "enabled",
                "focused", "scrollable", "editable", "password", "visible"}) {
            if (all.has(k)) o.put(k, all.get(k));
        }
        return o.put("sensitive", true);
    }

    static JSONObject describe(AccessibilityNodeInfo n, String ref, String id, int display) throws Exception {
        return describe(n, ref, id, display, false);
    }

    private static JSONObject describe(AccessibilityNodeInfo n, String ref, String id, int display, boolean brief) throws Exception {
        JSONObject o = new JSONObject();
        if (ref != null) o.put("ref", ref);
        if (id != null) o.put("nodeId", id);
        o.put("role", role(n));
        boolean secret = secret(n);
        if (n.getClassName() != null) o.put("class", n.getClassName().toString());
        String name = name(n);
        if (!name.isEmpty()) o.put("name", name);
        if (!empty(n.getText())) {
            if (secret && !brief) o.put("textLength", n.getText().length());
            else if (!secret) o.put("text", n.getText().toString());
        }
        if (!empty(n.getContentDescription())) o.put("desc", n.getContentDescription().toString());
        if (!empty(n.getHintText())) o.put("hint", n.getHintText().toString());
        if (n.getViewIdResourceName() != null) o.put("id", n.getViewIdResourceName());
        if (n.getPackageName() != null) o.put("package", n.getPackageName().toString());
        if (display < 0 && n.getWindow() != null) display = n.getWindow().getDisplayId();
        if (display >= 0) o.put("display", display);
        o.put("bounds", bounds(rect(n)));
        if (n.isClickable()) o.put("clickable", true);
        if (n.isLongClickable()) o.put("longClickable", true);
        if (n.isCheckable()) o.put("checked", n.isChecked());
        if (!n.isEnabled()) o.put("enabled", false);
        if (n.isFocused()) o.put("focused", true);
        if (n.isSelected()) o.put("selected", true);
        if (n.isScrollable()) o.put("scrollable", true);
        if (n.isEditable()) o.put("editable", true);
        if (n.isPassword()) o.put("password", true);
        if (!n.isVisibleToUser()) o.put("visible", false);
        if (n.isAccessibilityDataSensitive()) o.put("sensitive", true);
        if (!brief) semantics(n, o, secret);
        return o;
    }

    private static boolean secret(AccessibilityNodeInfo n) {
        return n.isPassword() || InputTypes.secret(n.getInputType());
    }

    private static void semantics(AccessibilityNodeInfo n, JSONObject o, boolean secret) throws Exception {
        JSONArray actions = new JSONArray(), custom = new JSONArray();
        JSONObject labels = new JSONObject();
        boolean canExpand = false, canCollapse = false;
        for (AccessibilityNodeInfo.AccessibilityAction a : n.getActionList()) {
            String an = ACTION_NAMES.get(a.getId());
            if (an == null) {
                JSONObject c = new JSONObject().put("id", a.getId());
                if (a.getLabel() != null) c.put("label", a.getLabel().toString());
                custom.put(c);
                continue;
            }
            actions.put(an);
            if (a.getLabel() != null && a.getLabel().length() > 0) labels.put(an, a.getLabel().toString());
            canExpand |= an.equals("expand");
            canCollapse |= an.equals("collapse");
        }
        if (actions.length() > 0) o.put("actions", actions);
        if (labels.length() > 0) o.put("actionLabels", labels);
        if (custom.length() > 0) o.put("customActions", custom);
        if (!empty(n.getStateDescription())) o.put("stateDescription", n.getStateDescription().toString());
        CharSequence supplemental = optional(n::getSupplementalDescription);
        if (!empty(supplemental)) o.put("supplementalDescription", supplemental.toString());
        if (!empty(n.getTooltipText())) o.put("tooltip", n.getTooltipText().toString());
        if (!empty(n.getContainerTitle())) o.put("containerTitle", n.getContainerTitle().toString());
        if (n.isHeading()) o.put("heading", true);
        if (!empty(n.getPaneTitle())) o.put("paneTitle", n.getPaneTitle().toString());
        if (n.isContentInvalid() || !empty(n.getError())) {
            o.put("invalid", true);
            if (!empty(n.getError())) o.put("error", n.getError().toString());
        }
        if (n.getLiveRegion() == View.ACCESSIBILITY_LIVE_REGION_POLITE) o.put("liveRegion", "polite");
        else if (n.getLiveRegion() == View.ACCESSIBILITY_LIVE_REGION_ASSERTIVE) o.put("liveRegion", "assertive");
        String input = InputTypes.name(n.getInputType());
        if (input != null) o.put("inputType", input);
        if (InputTypes.multiLine(n.getInputType()) || n.isMultiLine()) o.put("multiLine", true);
        Boolean required = optional(n::isFieldRequired);
        if (required != null && required) o.put("required", true);
        Integer expanded = optional(n::getExpandedState);
        if (expanded != null && expanded != AccessibilityNodeInfo.EXPANDED_STATE_UNDEFINED) {
            o.put("expanded", expanded != AccessibilityNodeInfo.EXPANDED_STATE_COLLAPSED);
        } else if (canExpand != canCollapse) {
            o.put("expanded", canCollapse);
        }
        Integer checked = optional(n::getChecked);
        if (checked != null && checked == AccessibilityNodeInfo.CHECKED_STATE_PARTIAL) o.put("checkedState", "mixed");
        else if (n.isCheckable()) o.put("checkedState", n.isChecked() ? "true" : "false");
        if (n.isAccessibilityFocused()) o.put("accessibilityFocused", true);
        if (!n.isImportantForAccessibility()) o.put("important", false);
        if (n.isEditable() && !secret && n.getTextSelectionStart() >= 0) {
            o.put("selection", new JSONArray().put(n.getTextSelectionStart()).put(n.getTextSelectionEnd()));
        }
        AccessibilityNodeInfo.RangeInfo range = n.getRangeInfo();
        if (range != null) {
            JSONObject g = new JSONObject().put("type", RANGE_TYPES[Math.max(0, Math.min(RANGE_TYPES.length - 1, range.getType()))]);
            if (range.getType() != AccessibilityNodeInfo.RangeInfo.RANGE_TYPE_INDETERMINATE) {
                g.put("min", (double) range.getMin()).put("max", (double) range.getMax()).put("current", (double) range.getCurrent());
            }
            o.put("range", g);
        }
        AccessibilityNodeInfo.CollectionInfo coll = n.getCollectionInfo();
        if (coll != null) {
            JSONObject c = new JSONObject().put("rows", coll.getRowCount()).put("columns", coll.getColumnCount())
                    .put("selectionMode", SELECTION_MODES[Math.max(0, Math.min(SELECTION_MODES.length - 1, coll.getSelectionMode()))]);
            if (coll.isHierarchical()) c.put("hierarchical", true);
            if (coll.getItemCount() != AccessibilityNodeInfo.CollectionInfo.UNDEFINED) c.put("itemCount", coll.getItemCount());
            o.put("collection", c);
        }
        AccessibilityNodeInfo.CollectionItemInfo item = n.getCollectionItemInfo();
        if (item != null) {
            JSONObject c = new JSONObject().put("row", item.getRowIndex()).put("rowSpan", item.getRowSpan())
                    .put("column", item.getColumnIndex()).put("columnSpan", item.getColumnSpan());
            if (item.isHeading()) c.put("heading", true);
            if (item.isSelected()) c.put("selected", true);
            if (item.getRowTitle() != null) c.put("rowTitle", item.getRowTitle());
            if (item.getColumnTitle() != null) c.put("columnTitle", item.getColumnTitle());
            o.put("collectionItem", c);
        }
        List<AccessibilityNodeInfo> labeledBy = optional(n::getLabeledByList);
        if (labeledBy == null) {
            AccessibilityNodeInfo one = n.getLabeledBy();
            labeledBy = one == null ? java.util.Collections.emptyList() : java.util.Collections.singletonList(one);
        }
        if (!labeledBy.isEmpty()) {
            JSONArray ids = new JSONArray();
            for (AccessibilityNodeInfo l : labeledBy) if (l != null) ids.put(nodeId(l));
            if (ids.length() > 0) o.put("labeledBy", ids);
        }
        AccessibilityNodeInfo before = n.getTraversalBefore(), after = n.getTraversalAfter();
        if (before != null) o.put("traversalBefore", nodeId(before));
        if (after != null) o.put("traversalAfter", nodeId(after));
    }

    private interface Getter<T> {
        T get();
    }

    private static <T> T optional(Getter<T> g) {
        try {
            return g.get();
        } catch (LinkageError | RuntimeException e) {
            return null;
        }
    }

    private static final String[] RANGE_TYPES = {"int", "float", "percent", "indeterminate"};
    private static final String[] SELECTION_MODES = {"none", "single", "multiple"};
    private static final java.util.Map<Integer, String> ACTION_NAMES = new java.util.HashMap<>();
    private static final java.util.Map<String, AccessibilityNodeInfo.AccessibilityAction> ACTIONS = new java.util.HashMap<>();

    private static void action(AccessibilityNodeInfo.AccessibilityAction a, String name) {
        ACTION_NAMES.put(a.getId(), name);
        ACTIONS.put(name, a);
    }

    static {
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_FOCUS, "focus");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_CLEAR_FOCUS, "clearFocus");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SELECT, "select");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_CLEAR_SELECTION, "clearSelection");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_CLICK, "click");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_LONG_CLICK, "longClick");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_ACCESSIBILITY_FOCUS, "accessibilityFocus");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_CLEAR_ACCESSIBILITY_FOCUS, "clearAccessibilityFocus");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_NEXT_AT_MOVEMENT_GRANULARITY, "nextAtGranularity");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_PREVIOUS_AT_MOVEMENT_GRANULARITY, "previousAtGranularity");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_NEXT_HTML_ELEMENT, "nextHtmlElement");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_PREVIOUS_HTML_ELEMENT, "previousHtmlElement");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_FORWARD, "scrollForward");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_BACKWARD, "scrollBackward");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_COPY, "copy");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_PASTE, "paste");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_CUT, "cut");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SET_SELECTION, "setSelection");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_EXPAND, "expand");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_COLLAPSE, "collapse");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_DISMISS, "dismiss");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SET_TEXT, "setText");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SHOW_ON_SCREEN, "showOnScreen");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_TO_POSITION, "scrollToPosition");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_UP, "scrollUp");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_DOWN, "scrollDown");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_LEFT, "scrollLeft");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_RIGHT, "scrollRight");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_IN_DIRECTION, "scrollInDirection");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_PAGE_UP, "pageUp");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_PAGE_DOWN, "pageDown");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_PAGE_LEFT, "pageLeft");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_PAGE_RIGHT, "pageRight");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_CONTEXT_CLICK, "contextClick");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SET_PROGRESS, "setProgress");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_MOVE_WINDOW, "moveWindow");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SHOW_TOOLTIP, "showTooltip");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_HIDE_TOOLTIP, "hideTooltip");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_PRESS_AND_HOLD, "pressAndHold");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_IME_ENTER, "imeEnter");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_DRAG_START, "dragStart");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_DRAG_DROP, "dragDrop");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_DRAG_CANCEL, "dragCancel");
        action(AccessibilityNodeInfo.AccessibilityAction.ACTION_SHOW_TEXT_SUGGESTIONS, "showTextSuggestions");
    }

    // Android cuts the edges of a view off at its parents one by one, so one scrolled out ends up with its left right of its right.
    private static Rect rect(AccessibilityNodeInfo n) {
        Rect r = new Rect();
        n.getBoundsInScreen(r);
        r.right = Math.max(r.left, r.right);
        r.bottom = Math.max(r.top, r.bottom);
        return r;
    }

    private static JSONArray bounds(Rect r) {
        return new JSONArray().put(r.left).put(r.top).put(r.right).put(r.bottom);
    }

    static String name(AccessibilityNodeInfo n) {
        if (!empty(n.getContentDescription())) return n.getContentDescription().toString();
        if (n.isEditable() && !empty(n.getHintText())) return n.getHintText().toString();
        AccessibilityNodeInfo label = n.getLabeledBy();
        if (label != null && !empty(label.getText()) && !secret(label) && !withheld(label)) return label.getText().toString().trim();
        if (!empty(n.getText()) && !secret(n)) return n.getText().toString();
        if (!empty(n.getHintText())) return n.getHintText().toString();
        return "";
    }

    static String role(AccessibilityNodeInfo n) {
        Bundle x = n.getExtras();
        String chrome = x == null ? null : x.getString("AccessibilityNodeInfo.chromeRole");
        if (chrome != null && !chrome.isEmpty()) {
            switch (chrome) {
                case "textField":
                case "searchBox":
                case "textFieldWithComboBox":
                    return "textbox";
                case "checkBox":
                    return "checkbox";
                case "radioButton":
                    return "radio";
                case "staticText":
                case "inlineTextBox":
                case "paragraph":
                    return "text";
                case "comboBoxSelect":
                case "comboBoxMenuButton":
                case "popUpButton":
                    return "combobox";
                case "toggleButton":
                case "switch":
                    return "switch";
                case "listBoxOption":
                case "menuListOption":
                    return "option";
                case "rootWebArea":
                case "webView":
                    return "document";
                case "genericContainer":
                    return n.getChildCount() == 0 && !empty(n.getText()) ? "text" : "group";
                default:
                    return chrome.toLowerCase(Locale.ROOT);
            }
        }
        String c = n.getClassName() == null ? "" : n.getClassName().toString();
        String s = c.substring(c.lastIndexOf('.') + 1);
        if (n.isEditable() || s.contains("EditText")) return "textbox";
        if (s.equals("Switch") || s.equals("SwitchCompat") || s.equals("ToggleButton")) return "switch";
        if (s.contains("CheckBox")) return "checkbox";
        if (s.contains("RadioButton")) return "radio";
        if (s.contains("Button")) return "button";
        if (s.equals("SeekBar") || s.equals("RatingBar")) return "slider";
        if (s.equals("ProgressBar")) return "progressbar";
        if (s.equals("Spinner")) return "combobox";
        if (s.contains("ImageView") || s.equals("Image")) return n.isClickable() ? "button" : "image";
        if (s.contains("TextView") || s.equals("Text")) return n.isClickable() ? "button" : "text";
        if (s.equals("WebView")) return "document";
        if (n.isScrollable()) return "list";
        if (n.isClickable()) return "button";
        return "group";
    }

    private static final class Match {
        final AccessibilityNodeInfo node;
        final String ref;
        double distance;
        String container;

        Match(AccessibilityNodeInfo node, String ref) {
            this.node = node;
            this.ref = ref;
        }
    }

    private static final class Query {
        final JSONObject local;
        List<String> inside;
        List<String> has;
        String direction;
        List<Rect> anchors;
        int maxDistance;

        Query(JSONObject local) {
            this.local = local;
        }
    }

    private static Query compile(JSONObject q, int depth) throws Exception {
        if (depth > 3) throw new Server.Failure("bad_params", "selectors nest at most 3 deep");
        Query c = new Query(q);
        if (q.has("inside")) c.inside = refs(sub(q, "inside"), depth);
        if (q.has("has")) c.has = refs(sub(q, "has"), depth);
        for (String d : DIRECTIONS) {
            if (!q.has(d)) continue;
            if (c.direction != null) throw new Server.Failure("bad_params", "give one of near, above, below, leftOf, rightOf");
            c.direction = d;
            c.anchors = new ArrayList<>();
            for (Match m : searchAll(compile(sub(q, d), depth + 1), sub(q, d), MAX_ANCHORS)) {
                c.anchors.add(rect(m.node));
            }
            c.maxDistance = q.optInt("maxDistance", d.equals("near") ? 300 : Integer.MAX_VALUE);
        }
        return c;
    }

    private static JSONObject sub(JSONObject q, String key) throws Exception {
        JSONObject o = q.optJSONObject(key);
        if (o == null || !selector(o)) throw new Server.Failure("bad_params", key + ": a selector");
        if (q.has("display") && !o.has("display")) o = new JSONObject(o.toString()).put("display", q.get("display"));
        return o;
    }

    private static List<String> refs(JSONObject q, int depth) throws Exception {
        List<String> out = new ArrayList<>();
        for (Match m : searchAll(compile(q, depth + 1), q, MAX_ANCHORS)) out.add(m.ref);
        return out;
    }

    private static boolean descends(String child, String parent) {
        return child.length() > parent.length() && child.startsWith(parent) && (parent.endsWith(":") || child.charAt(parent.length()) == '.');
    }

    private static boolean related(Match m, Query c) {
        if (c.inside != null) {
            for (String r : c.inside) if (descends(m.ref, r) && (m.container == null || r.length() > m.container.length())) m.container = r;
            if (m.container == null) return false;
        }
        if (c.has != null) {
            boolean ok = false;
            for (String r : c.has) if (descends(r, m.ref)) ok = true;
            if (!ok) return false;
        }
        if (c.direction != null) {
            Rect n = rect(m.node);
            double best = Double.MAX_VALUE;
            for (Rect a : c.anchors) {
                boolean side;
                switch (c.direction) {
                    case "above":
                        side = n.bottom <= a.top;
                        break;
                    case "below":
                        side = n.top >= a.bottom;
                        break;
                    case "leftOf":
                        side = n.right <= a.left;
                        break;
                    case "rightOf":
                        side = n.left >= a.right;
                        break;
                    default:
                        side = true;
                }
                if (!side || n.equals(a)) continue;
                int dx = Math.max(0, Math.max(a.left - n.right, n.left - a.right));
                int dy = Math.max(0, Math.max(a.top - n.bottom, n.top - a.bottom));
                double d = Math.sqrt((double) dx * dx + (double) dy * dy);
                if (d <= c.maxDistance) best = Math.min(best, d);
            }
            if (best == Double.MAX_VALUE) return false;
            m.distance = best;
        }
        return true;
    }

    private static boolean matches(AccessibilityNodeInfo n, JSONObject q, boolean hide) {
        boolean exact = q.optBoolean("exact", false);
        if (q.has("role") && !q.optString("role").equals(role(n))) return false;
        if (q.has("name") && !same(hide ? "" : name(n), q.optString("name"), exact)) return false;
        if (q.has("text") && !same(hide || n.getText() == null || secret(n) ? "" : n.getText().toString(), q.optString("text"), exact)) return false;
        if (q.has("desc") && !same(hide || n.getContentDescription() == null ? "" : n.getContentDescription().toString(), q.optString("desc"), exact)) return false;
        if (q.has("id")) {
            String id = n.getViewIdResourceName();
            String want = q.optString("id");
            if (id == null || !(id.equals(want) || id.endsWith(":id/" + want))) return false;
        }
        if (q.has("class") && (n.getClassName() == null || !n.getClassName().toString().equals(q.optString("class")))) return false;
        if (q.has("package") && (n.getPackageName() == null || !n.getPackageName().toString().equals(q.optString("package")))) return false;
        if (q.has("clickable") && n.isClickable() != q.optBoolean("clickable")) return false;
        if (q.has("checked") && (hide || !n.isCheckable() || n.isChecked() != q.optBoolean("checked"))) return false;
        if (q.has("editable") && n.isEditable() != q.optBoolean("editable")) return false;
        return !q.optBoolean("visibleOnly", true) || n.isVisibleToUser();
    }

    private static boolean same(String have, String want, boolean exact) {
        if (exact) return have.equals(want);
        return have.toLowerCase(Locale.ROOT).contains(want.toLowerCase(Locale.ROOT));
    }

    private static boolean selector(JSONObject q) {
        for (String k : new String[] {"role", "name", "text", "desc", "id", "class", "package", "inside", "has", "near", "above", "below", "leftOf", "rightOf"}) {
            if (q.has(k)) return true;
        }
        return false;
    }

    private static List<Match> search(JSONObject q, int max) throws Exception {
        return searchAll(compile(q, 0), q, max);
    }

    private static List<Match> searchAll(Query c, JSONObject q, int max) throws Exception {
        List<Match> out = new ArrayList<>();
        int[] budget = {MAX_NODES};
        int cap = c.direction != null || c.inside != null || c.has != null ? MAX_ANCHORS : max;
        long start = SystemClock.uptimeMillis();
        for (AccessibilityWindowInfo w : windows(q)) {
            AccessibilityNodeInfo root = w.getRoot();
            if (root != null) collect(root, "w" + w.getId() + ":", c, false, out, cap, budget);
            if (out.size() >= cap) break;
        }
        if (out.size() < cap) readAll(q.optInt("display", -1), start);
        if (c.inside != null) {
            List<Match> inner = new ArrayList<>();
            for (Match m : out) {
                boolean smaller = false;
                for (Match o : out) if (o != m && descends(o.container, m.container) && descends(o.ref, m.container)) smaller = true;
                if (!smaller) inner.add(m);
            }
            out = inner;
        }
        if (c.has != null) {
            List<Match> inner = new ArrayList<>();
            for (Match m : out) {
                boolean smaller = false;
                for (Match o : out) if (o != m && descends(o.ref, m.ref)) smaller = true;
                if (!smaller) inner.add(m);
            }
            out = inner;
        }
        if (c.direction != null) out.sort(Comparator.comparingDouble(m -> m.distance));
        if (out.size() > max) out = new ArrayList<>(out.subList(0, max));
        return out;
    }

    private static void collect(AccessibilityNodeInfo n, String path, Query c, boolean withheld, List<Match> out, int max, int[] budget)
            throws Exception {
        if (out.size() >= max || budget[0]-- <= 0) return;
        sawNode(n);
        boolean hide = withheld || Agents.asking() && n.isAccessibilityDataSensitive();
        if (matches(n, c.local, hide)) {
            Match m = new Match(n, path);
            if (related(m, c)) out.add(m);
        }
        for (int i = 0; i < n.getChildCount() && out.size() < max; i++) {
            AccessibilityNodeInfo k = n.getChild(i);
            if (k != null) collect(k, path + (path.endsWith(":") ? "" : ".") + i, c, hide, out, max, budget);
        }
    }

    private static Match resolve(String ref) throws Exception {
        int colon = ref.indexOf(':');
        if (!ref.startsWith("w") || colon < 0) throw new Server.Failure("bad_params", "ref: as ui.tree or ui.find returned it");
        int id = Integer.parseInt(ref.substring(1, colon));
        for (AccessibilityWindowInfo w : windows(new JSONObject())) {
            if (w.getId() != id) continue;
            AccessibilityNodeInfo n = w.getRoot();
            String path = ref.substring(colon + 1);
            if (n != null && !path.isEmpty()) {
                for (String part : path.split("\\.")) {
                    int i = Integer.parseInt(part);
                    n = i < n.getChildCount() ? n.getChild(i) : null;
                    if (n == null) break;
                }
            }
            if (n != null) return new Match(n, ref);
        }
        throw new Server.Failure("not_found", "the element " + ref + " is gone; find it again");
    }

    static JSONObject find(JSONObject p) throws Exception {
        return reading(() -> readMatches(p));
    }

    private static JSONObject readMatches(JSONObject p) throws Exception {
        if (!selector(p)) throw new Server.Failure("bad_params", "give at least one of role, name, text, desc, id, class, package, inside, has, near, above, below, leftOf, rightOf");
        int limit = Math.min(p.optInt("limit", 20), MAX_MATCHES);
        boolean before = web;
        fresh(p.optInt("display", -1));
        long start = SystemClock.uptimeMillis();
        List<Match> ms = search(p, limit);
        if (web && !before) {
            start = SystemClock.uptimeMillis();
            ms = search(p, limit);
        }
        JSONArray a = new JSONArray();
        for (Match m : ms) a.put(describe(m.node, m.ref));
        return moving(new JSONObject().put("matches", a), p.optInt("display", -1), start);
    }

    // Only a page can be behind its tree, so a view of an app is used as it is found.
    private static Match resolveId(String id) throws Exception {
        int window = UiIds.window(id);
        if (window < 0) throw new Server.Failure("bad_params", "nodeId: as ui.tree, ui.find or ui.subscribe gave it");
        AccessibilityNodeInfo cached = UiStream.lookup(id);
        if (cached != null && cached.refresh()) {
            if (inPage(cached)) {
                still(displayOf(cached));
                cached.refresh();
            }
            return new Match(cached, null);
        }
        Match m = walkTo(id, window);
        if (m != null && m.node.refresh() && !inPage(m.node)) return m;
        fresh(m == null ? -1 : displayOf(m.node));
        m = walkTo(id, window);
        if (m == null) throw new Server.Failure("not_found", "the element " + id + " is gone");
        return m;
    }

    private static boolean inPage(AccessibilityNodeInfo n) {
        Bundle x = n.getExtras();
        return x != null && x.getString("AccessibilityNodeInfo.chromeRole") != null;
    }

    // Chromium answers yes to a click it then drops while its tree has no action for the element yet (DECISIONS 164).
    private static boolean takesClicks(AccessibilityNodeInfo n) {
        Bundle x = n.getExtras();
        if (x == null || !x.containsKey("AccessibilityNodeInfo.unclippedTop") || x.containsKey(CLICKABLE_SCORE)) return true;
        AccessibilityNodeInfo only = n.getChildCount() == 1 ? n.getChild(0) : null;
        return only != null && only.getExtras().containsKey(CLICKABLE_SCORE);
    }

    private static int displayOf(AccessibilityNodeInfo n) {
        AccessibilityWindowInfo w = n.getWindow();
        return w == null ? -1 : w.getDisplayId();
    }

    private static int aimedAt(JSONObject p) throws Exception {
        int window = -1;
        if (p.has("nodeId")) window = UiIds.window(p.getString("nodeId"));
        else if (p.has("ref")) window = UiIds.window(p.getString("ref") + ".");
        else return p.optInt("display", -1);
        if (window >= 0) for (AccessibilityWindowInfo w : windows(new JSONObject())) if (w.getId() == window) return w.getDisplayId();
        return -1;
    }

    private static Match walkTo(String id, int window) throws Exception {
        for (AccessibilityWindowInfo w : windows(new JSONObject())) {
            if (w.getId() != window) continue;
            AccessibilityNodeInfo root = w.getRoot();
            if (root == null) break;
            Walk k = new Walk(window, w.getDisplayId());
            List<AccessibilityNodeInfo> stack = new ArrayList<>();
            List<String> ids = new ArrayList<>();
            List<String> refs = new ArrayList<>();
            stack.add(root);
            ids.add(k.id(root, null, 0));
            refs.add("w" + window + ":");
            int budget = MAX_NODES;
            while (!stack.isEmpty() && budget-- > 0) {
                int last = stack.size() - 1;
                AccessibilityNodeInfo n = stack.remove(last);
                String nid = ids.remove(last), ref = refs.remove(last);
                if (nid.equals(id)) return new Match(n, ref);
                List<AccessibilityNodeInfo> cs = new ArrayList<>();
                List<Integer> at = new ArrayList<>();
                List<String> cids = k.kids(n, nid, cs, at);
                for (int i = cs.size() - 1; i >= 0; i--) {
                    stack.add(cs.get(i));
                    ids.add(cids.get(i));
                    refs.add(ref + (ref.endsWith(":") ? "" : ".") + at.get(i));
                }
            }
        }
        return null;
    }

    private static Match ready(JSONObject p, long deadline) throws Exception {
        int display = aimedAt(p);
        if (!p.has("nodeId")) fresh(display);
        Hwc.boost(display);
        if (p.has("nodeId")) return resolveId(p.getString("nodeId"));
        if (p.has("ref")) return resolve(p.getString("ref"));
        if (!selector(p)) throw new Server.Failure("bad_params", "give nodeId, ref or a selector");
        int index = p.optInt("index", 0);
        Rect last = null;
        WaitLimit limit = new WaitLimit(deadline);
        for (;;) {
            long start = SystemClock.uptimeMillis();
            List<Match> ms = search(p, index + 1);
            limit.excuses(start, SystemClock.uptimeMillis());
            if (ms.size() > index) {
                Match m = ms.get(index);
                m.node.refresh();
                Rect r = rect(m.node);
                if (m.node.isEnabled() && !r.isEmpty() && r.equals(last)) return m;
                last = r;
            } else {
                last = null;
            }
            if (limit.over(SystemClock.uptimeMillis())) throw new Server.Failure("timeout", "no visible, enabled and settled element matches");
            pause(display, 100);
        }
    }

    static JSONObject waitFor(JSONObject p) throws Exception {
        return reading(() -> readUntil(p));
    }

    private static JSONObject readUntil(JSONObject p) throws Exception {
        if (!selector(p)) throw new Server.Failure("bad_params", "give a selector");
        WaitLimit limit = new WaitLimit(SystemClock.uptimeMillis() + Math.min(p.optLong("timeoutMs", 5000), 60000));
        boolean gone = p.optBoolean("gone", false);
        fresh(p.optInt("display", -1));
        for (;;) {
            long start = SystemClock.uptimeMillis();
            List<Match> ms = search(p, 1);
            boolean excused = limit.excuses(start, SystemClock.uptimeMillis());
            if (gone && ms.isEmpty() && !excused) return new JSONObject();
            if (!gone && !ms.isEmpty()) {
                return moving(new JSONObject().put("match", describe(ms.get(0).node, ms.get(0).ref)), p.optInt("display", -1), start);
            }
            if (limit.over(SystemClock.uptimeMillis())) throw new Server.Failure("timeout", gone ? "the element is still there" : "nothing matches");
            pause(p.optInt("display", -1), 100);
        }
    }

    static JSONObject act(JSONObject p) throws Exception {
        return reading(() -> actOn(p));
    }

    private static JSONObject actOn(JSONObject p) throws Exception {
        String action = p.optString("action", "click");
        long deadline = SystemClock.uptimeMillis() + Math.min(p.optLong("timeoutMs", 5000), 60000);
        Match m = ready(p, deadline);
        AccessibilityNodeInfo n = m.node;
        Hwc.boost(displayOf(n));
        reachable(n);
        if ((action.equals("copy") || action.equals("cut")) && withheld(n)) {
            throw new Server.Failure("rejected", "the app marks this element as sensitive");
        }
        Prints.acted(Set.of(Math.max(0, displayOf(n))));
        boolean ok;
        String via = "accessibility";
        switch (action) {
            case "click":
            case "longClick": {
                int a = action.equals("click") ? AccessibilityNodeInfo.ACTION_CLICK : AccessibilityNodeInfo.ACTION_LONG_CLICK;
                AccessibilityNodeInfo target = n;
                while (target != null && !(action.equals("click") ? target.isClickable() : target.isLongClickable())) target = target.getParent();
                ok = target != null && (a != AccessibilityNodeInfo.ACTION_CLICK || takesClicks(target)) && target.performAction(a);
                if (!ok) {
                    tap(n, action.equals("longClick") ? 600 : 50);
                    ok = true;
                    via = "tap";
                }
                break;
            }
            case "tap":
                tap(n, 50);
                ok = true;
                via = "tap";
                break;
            case "setText":
            case "clear": {
                Bundle b = new Bundle();
                b.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, action.equals("clear") ? "" : Limits.text(p, "value"));
                ok = n.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, b);
                break;
            }
            case "focus":
                ok = n.performAction(AccessibilityNodeInfo.ACTION_FOCUS) || n.performAction(AccessibilityNodeInfo.ACTION_ACCESSIBILITY_FOCUS);
                break;
            case "scrollForward":
                ok = n.performAction(AccessibilityNodeInfo.ACTION_SCROLL_FORWARD);
                break;
            case "scrollBackward":
                ok = n.performAction(AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD);
                break;
            case "showOnScreen":
                ok = n.performAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SHOW_ON_SCREEN.getId());
                break;
            case "accessibilityFocus":
            case "clearAccessibilityFocus":
            case "select":
            case "expand":
            case "collapse":
            case "dismiss":
            case "copy":
            case "cut":
            case "paste":
            case "contextClick":
            case "imeEnter":
                ok = n.performAction(ACTIONS.get(action).getId());
                break;
            case "setProgress": {
                if (!(p.opt("progress") instanceof Number)) throw new Server.Failure("bad_params", "progress: a number");
                Bundle b = new Bundle();
                b.putFloat(AccessibilityNodeInfo.ACTION_ARGUMENT_PROGRESS_VALUE, (float) p.getDouble("progress"));
                ok = n.performAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SET_PROGRESS.getId(), b);
                break;
            }
            case "setSelection": {
                if (!p.has("start")) throw new Server.Failure("bad_params", "start: required");
                Bundle b = new Bundle();
                b.putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_START_INT, p.getInt("start"));
                b.putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_END_INT, p.optInt("end", p.getInt("start")));
                ok = n.performAction(AccessibilityNodeInfo.ACTION_SET_SELECTION, b);
                break;
            }
            case "nextAtGranularity":
            case "previousAtGranularity": {
                Integer g = GRANULARITIES.get(p.optString("granularity", ""));
                if (g == null) throw new Server.Failure("bad_params", "granularity: character, word, line, paragraph or page");
                Bundle b = new Bundle();
                b.putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_MOVEMENT_GRANULARITY_INT, g);
                b.putBoolean(AccessibilityNodeInfo.ACTION_ARGUMENT_EXTEND_SELECTION_BOOLEAN, p.optBoolean("extendSelection", false));
                ok = n.performAction(action.equals("nextAtGranularity") ? AccessibilityNodeInfo.ACTION_NEXT_AT_MOVEMENT_GRANULARITY
                        : AccessibilityNodeInfo.ACTION_PREVIOUS_AT_MOVEMENT_GRANULARITY, b);
                break;
            }
            case "custom": {
                if (!(p.opt("customId") instanceof Number)) throw new Server.Failure("bad_params", "customId: an id from customActions");
                int id = p.getInt("customId");
                boolean offered = false;
                for (AccessibilityNodeInfo.AccessibilityAction a : n.getActionList()) offered |= a.getId() == id && !ACTION_NAMES.containsKey(id);
                if (!offered) throw new Server.Failure("bad_params", "customId: the element offers no such custom action");
                ok = n.performAction(id);
                break;
            }
            default:
                throw new Server.Failure("bad_params", "action: click, longClick, tap, setText, clear, focus, scrollForward, scrollBackward, showOnScreen, "
                        + "accessibilityFocus, clearAccessibilityFocus, select, expand, collapse, dismiss, copy, cut, paste, contextClick, imeEnter, "
                        + "setProgress, setSelection, nextAtGranularity, previousAtGranularity, custom");
        }
        if (!ok) throw new Server.Failure("rejected", "the element refused " + action);
        JSONObject r = new JSONObject().put("via", via).put("nodeId", p.has("nodeId") ? p.getString("nodeId") : nodeId(n));
        if (m.ref != null) r.put("ref", m.ref);
        return r;
    }

    private static final java.util.Map<String, Integer> GRANULARITIES = new java.util.HashMap<>();

    static {
        GRANULARITIES.put("character", AccessibilityNodeInfo.MOVEMENT_GRANULARITY_CHARACTER);
        GRANULARITIES.put("word", AccessibilityNodeInfo.MOVEMENT_GRANULARITY_WORD);
        GRANULARITIES.put("line", AccessibilityNodeInfo.MOVEMENT_GRANULARITY_LINE);
        GRANULARITIES.put("paragraph", AccessibilityNodeInfo.MOVEMENT_GRANULARITY_PARAGRAPH);
        GRANULARITIES.put("page", AccessibilityNodeInfo.MOVEMENT_GRANULARITY_PAGE);
    }

    private static final String[] GLOBAL = {"back", "home", "recents", "notifications", "quickSettings", "powerDialog", "lockScreen"};
    private static final int[] GLOBAL_ACTIONS = {
        AccessibilityService.GLOBAL_ACTION_BACK, AccessibilityService.GLOBAL_ACTION_HOME, AccessibilityService.GLOBAL_ACTION_RECENTS,
        AccessibilityService.GLOBAL_ACTION_NOTIFICATIONS, AccessibilityService.GLOBAL_ACTION_QUICK_SETTINGS,
        AccessibilityService.GLOBAL_ACTION_POWER_DIALOG, AccessibilityService.GLOBAL_ACTION_LOCK_SCREEN,
    };
    private static final int[] GLOBAL_KEYS = {KeyEvent.KEYCODE_BACK, KeyEvent.KEYCODE_HOME, KeyEvent.KEYCODE_APP_SWITCH, KeyEvent.KEYCODE_NOTIFICATION};

    static JSONObject global(JSONObject p) throws Exception {
        String action = p.optString("action", "");
        int i = java.util.Arrays.asList(GLOBAL).indexOf(action);
        if (i < 0) throw new Server.Failure("bad_params", "action: " + String.join(", ", GLOBAL));
        int display = p.optInt("display", 0);
        if (display < 0) throw new Server.Failure("bad_params", "display must be a display id");
        Hwc.boost(display);
        ReachService r = Reach.bridge();
        if (r != null && display == 0) {
            if (!r.performGlobalAction(GLOBAL_ACTIONS[i])) throw new Server.Failure("rejected", "Android refused " + action);
            return new JSONObject().put("via", "accessibility");
        }
        if (i < GLOBAL_KEYS.length) {
            Input.key(new JSONObject().put("code", GLOBAL_KEYS[i]).put("display", display));
            return new JSONObject().put("via", "key");
        }
        if (display != 0) throw new Server.Failure("unsupported", action + " exists only on display 0");
        if (!reading(() -> ui().performGlobalAction(GLOBAL_ACTIONS[i]))) throw new Server.Failure("rejected", "Android refused " + action);
        return new JSONObject().put("via", "accessibility");
    }

    private static void reachable(AccessibilityNodeInfo n) throws Exception {
        Agents.element(n);
        if (Agents.asking()) Agents.screen(displayOf(n));
    }

    private static void tap(AccessibilityNodeInfo n, int ms) throws Exception {
        Rect r = rect(n);
        if (r.isEmpty()) throw new Server.Failure("rejected", "the element is off screen; scroll it into view first");
        int display = n.getWindow() != null ? n.getWindow().getDisplayId() : 0;
        Input.tap(new JSONObject().put("display", display).put("x", r.centerX()).put("y", r.centerY()).put("ms", ms));
    }

    static JSONObject capture(JSONObject p) throws Exception {
        return reading(() -> captureElement(p));
    }

    private static JSONObject captureElement(JSONObject p) throws Exception {
        long deadline = SystemClock.uptimeMillis() + Math.min(p.optLong("timeoutMs", 5000), 60000);
        Match m = ready(p, deadline);
        reachable(m.node);
        Rect r = rect(m.node);
        if (r.isEmpty()) throw new Server.Failure("not_found", "the element is off screen");
        int pad = Math.max(0, Math.min(p.optInt("pad", 0), 500));
        r.inset(-pad, -pad);
        int display = m.node.getWindow() != null ? m.node.getWindow().getDisplayId() : 0;
        Bitmap screen = Screenshots.shown(display);
        Bitmap crop = null;
        Bitmap b = null;
        try {
            if (!r.intersect(0, 0, screen.getWidth(), screen.getHeight())) throw new Server.Failure("not_found", "the element is off screen");
            crop = Bitmap.createBitmap(screen, r.left, r.top, r.width(), r.height());
            b = crop;
            int max = p.optInt("maxSize", 0);
            if (max > 0 && Math.max(b.getWidth(), b.getHeight()) > max) {
                float k = (float) max / Math.max(b.getWidth(), b.getHeight());
                b = Bitmap.createScaledBitmap(crop, Math.max(1, Math.round(b.getWidth() * k)), Math.max(1, Math.round(b.getHeight() * k)), true);
            }
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            b.compress(Bitmap.CompressFormat.PNG, 100, out);
            return new JSONObject().put("ref", m.ref).put("display", display).put("bounds", bounds(r))
                    .put("width", b.getWidth()).put("height", b.getHeight()).put("png", Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP));
        } finally {
            if (b != null && b != crop && b != screen) b.recycle();
            if (crop != null && crop != screen) crop.recycle();
            screen.recycle();
        }
    }

    static Bitmap screenshot() throws Exception {
        if (Reach.off() || Reach.excludedForeground() != null) throw new Server.Failure("not_ready", "no frame yet");
        Bitmap b = reading(() -> ui().takeScreenshot());
        if (b == null) throw new Server.Failure("not_ready", "no screenshot of display 0");
        if (b.getConfig() == Bitmap.Config.HARDWARE) {
            Bitmap sw = b.copy(Bitmap.Config.ARGB_8888, false);
            b.recycle();
            if (sw == null) throw new Server.Failure("not_ready", "no screenshot of display 0");
            return sw;
        }
        return b;
    }

    static boolean commitOnDisplay(int display, String text) throws Exception {
        return reading(() -> appendText(display, text));
    }

    private static boolean appendText(int display, String text) throws Exception {
        Agents.readable(display);
        List<AccessibilityWindowInfo> ws = windows(new JSONObject().put("display", display));
        AccessibilityNodeInfo target = null;
        for (AccessibilityWindowInfo w : ws) {
            AccessibilityNodeInfo root = w.getRoot();
            if (root == null) continue;
            AccessibilityNodeInfo f = root.findFocus(AccessibilityNodeInfo.FOCUS_INPUT);
            if (f != null && f.isEditable()) {
                target = f;
                break;
            }
        }
        if (target == null) return false;
        CharSequence cur = target.getText();
        String next = (cur == null ? "" : cur.toString()) + text;
        Bundle b = new Bundle();
        b.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, next);
        return target.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, b);
    }

    static boolean setFocusedText(int display, String text) throws Exception {
        return reading(() -> replaceText(display, text));
    }

    private static boolean replaceText(int display, String text) throws Exception {
        Agents.readable(display);
        List<AccessibilityWindowInfo> ws = windows(new JSONObject().put("display", display));
        for (AccessibilityWindowInfo w : ws) {
            AccessibilityNodeInfo root = w.getRoot();
            if (root == null) continue;
            AccessibilityNodeInfo f = root.findFocus(AccessibilityNodeInfo.FOCUS_INPUT);
            if (f != null && f.isEditable()) {
                Bundle b = new Bundle();
                b.putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, text);
                return f.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, b);
            }
        }
        return false;
    }

    static JSONObject scrollTo(JSONObject p) throws Exception {
        return reading(() -> scrollUntil(p));
    }

    private static JSONObject scrollUntil(JSONObject p) throws Exception {
        if (!selector(p)) throw new Server.Failure("bad_params", "give a selector");
        int max = Math.min(p.optInt("maxScrolls", 20), 100);
        JSONObject sel = new JSONObject(p.toString()).put("visibleOnly", false);
        fresh(p.optInt("display", -1));
        boolean acted = false;
        for (int i = 0; i <= max; i++) {
            long start = SystemClock.uptimeMillis();
            List<Match> ms = search(sel, 1);
            if (!ms.isEmpty()) {
                Match m = ms.get(0);
                if (!m.node.isVisibleToUser()) m.node.performAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SHOW_ON_SCREEN.getId());
                m.node.refresh();
                if (m.node.isVisibleToUser()) {
                    return moving(new JSONObject().put("match", describe(m.node, m.ref)).put("scrolls", i), p.optInt("display", -1), start);
                }
            }
            AccessibilityNodeInfo container = p.has("container") ? resolve(p.getString("container")).node : scrollable(p);
            if (container != null) reachable(container);
            if (container != null && !acted) Prints.acted(Set.of(Math.max(0, displayOf(container))));
            acted = true;
            if (container == null || !container.performAction(AccessibilityNodeInfo.ACTION_SCROLL_FORWARD)) break;
            pause(displayOf(container), 300);
        }
        throw new Server.Failure("not_found", "scrolled to the end and nothing matches");
    }

    private static AccessibilityNodeInfo scrollable(JSONObject p) throws Exception {
        JSONObject q = new JSONObject();
        if (p.has("display")) q.put("display", p.get("display"));
        AccessibilityNodeInfo best = null;
        int area = 0;
        for (AccessibilityWindowInfo w : windows(q)) {
            if (w.getType() != AccessibilityWindowInfo.TYPE_APPLICATION || w.getRoot() == null) continue;
            List<AccessibilityNodeInfo> stack = new ArrayList<>();
            stack.add(w.getRoot());
            int budget = MAX_NODES;
            while (!stack.isEmpty() && budget-- > 0) {
                AccessibilityNodeInfo n = stack.remove(stack.size() - 1);
                if (n.isScrollable() && n.isVisibleToUser()) {
                    Rect r = rect(n);
                    if (r.width() * r.height() > area) {
                        area = r.width() * r.height();
                        best = n;
                    }
                }
                for (int i = 0; i < n.getChildCount(); i++) {
                    AccessibilityNodeInfo c = n.getChild(i);
                    if (c != null) stack.add(c);
                }
            }
        }
        return best;
    }

    static JSONObject views(JSONObject p) throws Exception {
        IBinder b = (IBinder) Class.forName("android.os.ServiceManager").getMethod("getService", String.class).invoke(null, "activity");
        ParcelFileDescriptor[] pipe = ParcelFileDescriptor.createPipe();
        String[] args = {"top"};
        Thread t = new Thread(() -> {
            try {
                b.dump(pipe[1].getFileDescriptor(), args);
            } catch (Exception ignored) {
            } finally {
                try {
                    pipe[1].close();
                } catch (Exception ignored) {
                }
            }
        });
        t.start();
        byte[] out;
        try (FileInputStream f = new FileInputStream(pipe[0].getFileDescriptor())) {
            out = f.readAllBytes();
        } finally {
            pipe[0].close();
        }
        String s = new String(out, StandardCharsets.UTF_8);
        if (s.length() > 4 << 20) s = s.substring(0, 4 << 20);
        return new JSONObject().put("text", s);
    }
}
