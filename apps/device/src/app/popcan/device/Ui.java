package app.popcan.device;

import android.accessibilityservice.AccessibilityServiceInfo;
import android.app.UiAutomation;
import android.content.ComponentName;
import android.content.ContentResolver;
import android.graphics.Bitmap;
import android.content.Context;
import android.graphics.Rect;
import android.os.Bundle;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.IBinder;
import android.os.ParcelFileDescriptor;
import android.os.SystemClock;
import android.provider.Settings;
import android.util.Base64;
import android.util.SparseArray;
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
import org.json.JSONArray;
import org.json.JSONObject;

final class Ui {
    private static final long IDLE_MS = 15000;
    private static final int MAX_NODES = 5000;
    private static final int MAX_MATCHES = 50;
    private static final int MAX_ANCHORS = 200;
    private static final String[] DIRECTIONS = {"near", "above", "below", "leftOf", "rightOf"};

    private static Context context;
    private static Handler handler;
    private static UiAutomation automation;
    private static boolean watching;
    private static java.util.Set<Integer> watched;
    private static final Runnable idle = Ui::disconnectIfIdle;
    private static final java.util.Map<Integer, JSONObject> pendingChanges = new java.util.HashMap<>();
    private static final java.util.Map<Integer, Runnable> changeTimers = new java.util.HashMap<>();
    private static volatile boolean web;

    private Ui() {}

    static void start(Context c) {
        context = c;
        HandlerThread t = new HandlerThread("popcan-ui");
        t.start();
        handler = new Handler(t.getLooper());
        setWeb(false);
    }

    private static String marker() {
        return new ComponentName(context, WebAccessibility.class).flattenToString();
    }

    private static synchronized void setWeb(boolean on) {
        ContentResolver cr = context.getContentResolver();
        String current = Settings.Secure.getString(cr, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES);
        StringBuilder next = new StringBuilder();
        if (current != null) {
            for (String s : current.split(":")) {
                if (s.isEmpty() || s.equals(marker())) continue;
                if (next.length() > 0) next.append(':');
                next.append(s);
            }
        }
        boolean others = next.length() > 0;
        if (on) next.append(others ? ":" : "").append(marker());
        String value = next.toString();
        if (!value.equals(current == null ? "" : current)) {
            Settings.Secure.putString(cr, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES, value);
            if (on) Settings.Secure.putInt(cr, Settings.Secure.ACCESSIBILITY_ENABLED, 1);
        }
        web = on;
    }

    private static void sawNode(AccessibilityNodeInfo n) {
        if (web || n.getChildCount() != 0) return;
        CharSequence c = n.getClassName();
        CharSequence d = n.getContentDescription();
        if ((c != null && "android.webkit.WebView".contentEquals(c)) || (d != null && "Web View".contentEquals(d))) {
            setWeb(true);
            long until = SystemClock.uptimeMillis() + 5000;
            do {
                SystemClock.sleep(200);
                clearCache();
            } while (SystemClock.uptimeMillis() < until && (!n.refresh() || n.getChildCount() == 0));
        }
    }

    private static synchronized UiAutomation ui() throws Exception {
        handler.removeCallbacks(idle);
        if (!watching) handler.postDelayed(idle, IDLE_MS);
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
        u.setOnAccessibilityEventListener(Ui::onEvent);
        long until = SystemClock.uptimeMillis() + 3000;
        while (u.getWindowsOnAllDisplays().size() == 0 && SystemClock.uptimeMillis() < until) SystemClock.sleep(50);
        automation = u;
        return u;
    }

    private static synchronized void clearCache() {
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

    private static synchronized void disconnectIfIdle() {
        if (watching || automation == null) return;
        try {
            UiAutomation.class.getMethod("disconnect").invoke(automation);
        } catch (Exception ignored) {
        }
        automation = null;
        if (web) setWeb(false);
    }

    static JSONObject watch(JSONObject p) throws Exception {
        boolean on = p.optBoolean("on", true);
        boolean one = p.has("display");
        int display = p.optInt("display", -1);
        if (one && display < 0) throw new Server.Failure("bad_params", "display must be a display id");
        JSONObject r = new JSONObject();
        synchronized (Ui.class) {
            if (!one) {
                watched = null;
                watching = on;
            } else if (on) {
                if (!watching) watched = new java.util.TreeSet<>();
                if (watched != null) watched.add(display);
                watching = true;
            } else if (watching) {
                if (watched == null) throw new Server.Failure("bad_params", "every display is watched; turn it off without display or watch displays one by one");
                watched.remove(display);
                if (watched.isEmpty()) {
                    watched = null;
                    watching = false;
                }
            }
            r.put("watching", watching);
            if (watching && watched != null) r.put("displays", new JSONArray(watched));
            on = watching;
        }
        if (on) ui();
        else {
            handler.removeCallbacks(idle);
            handler.postDelayed(idle, IDLE_MS);
        }
        return r;
    }

    private static void onEvent(AccessibilityEvent e) {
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
                if (!watching || (watched != null && !watched.contains(display))) return;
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
            if (!watching || (watched != null && !watched.contains(display))) d = null;
        }
        if (d != null) Server.emit("ui.changed", d);
    }

    private static List<AccessibilityWindowInfo> windows(JSONObject p) throws Exception {
        UiAutomation u = ui();
        List<AccessibilityWindowInfo> out = new ArrayList<>();
        SparseArray<List<AccessibilityWindowInfo>> all = u.getWindowsOnAllDisplays();
        boolean one = p.has("display");
        int want = p.optInt("display", 0);
        for (int i = 0; i < all.size(); i++) {
            if (one && all.keyAt(i) != want) continue;
            out.addAll(all.valueAt(i));
        }
        return out;
    }

    static JSONObject tree(JSONObject p) throws Exception {
        boolean before = web;
        JSONObject r = treeOnce(p);
        return web && !before ? treeOnce(p) : r;
    }

    private static JSONObject treeOnce(JSONObject p) throws Exception {
        boolean compact = p.optBoolean("compact", false);
        JSONArray ws = new JSONArray();
        int[] budget = {MAX_NODES};
        for (AccessibilityWindowInfo w : windows(p)) {
            AccessibilityNodeInfo root = w.getRoot();
            JSONObject o = window(w);
            if (root != null) {
                JSONArray nodes = new JSONArray();
                node(root, "w" + w.getId() + ":", compact, budget, nodes);
                o.put("nodes", nodes);
            }
            ws.put(o);
        }
        return new JSONObject().put("windows", ws).put("truncated", budget[0] <= 0);
    }

    private static JSONObject window(AccessibilityWindowInfo w) throws Exception {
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

    private static void node(AccessibilityNodeInfo n, String path, boolean compact, int[] budget, JSONArray out) throws Exception {
        if (budget[0]-- <= 0) return;
        sawNode(n);
        boolean keep = !compact || meaningful(n);
        JSONArray kids = keep ? new JSONArray() : out;
        for (int i = 0; i < n.getChildCount(); i++) {
            AccessibilityNodeInfo c = n.getChild(i);
            if (c != null) node(c, path + (path.endsWith(":") ? "" : ".") + i, compact, budget, kids);
        }
        if (!keep) return;
        JSONObject o = describe(n, path);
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
        JSONObject o = new JSONObject().put("ref", ref).put("role", role(n));
        if (n.getClassName() != null) o.put("class", n.getClassName().toString());
        String name = name(n);
        if (!name.isEmpty()) o.put("name", name);
        if (!empty(n.getText())) o.put("text", n.getText().toString());
        if (!empty(n.getContentDescription())) o.put("desc", n.getContentDescription().toString());
        if (!empty(n.getHintText())) o.put("hint", n.getHintText().toString());
        if (n.getViewIdResourceName() != null) o.put("id", n.getViewIdResourceName());
        if (n.getPackageName() != null) o.put("package", n.getPackageName().toString());
        Rect r = new Rect();
        n.getBoundsInScreen(r);
        o.put("bounds", bounds(r));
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
        return o;
    }

    private static JSONArray bounds(Rect r) {
        return new JSONArray().put(r.left).put(r.top).put(r.right).put(r.bottom);
    }

    static String name(AccessibilityNodeInfo n) {
        if (!empty(n.getContentDescription())) return n.getContentDescription().toString();
        if (n.isEditable() && !empty(n.getHintText())) return n.getHintText().toString();
        AccessibilityNodeInfo label = n.getLabeledBy();
        if (label != null && !empty(label.getText())) return label.getText().toString().trim();
        if (!empty(n.getText())) return n.getText().toString();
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
                Rect r = new Rect();
                m.node.getBoundsInScreen(r);
                c.anchors.add(r);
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
            Rect n = new Rect();
            m.node.getBoundsInScreen(n);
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

    private static boolean matches(AccessibilityNodeInfo n, JSONObject q) {
        boolean exact = q.optBoolean("exact", false);
        if (q.has("role") && !q.optString("role").equals(role(n))) return false;
        if (q.has("name") && !same(name(n), q.optString("name"), exact)) return false;
        if (q.has("text") && !same(n.getText() == null ? "" : n.getText().toString(), q.optString("text"), exact)) return false;
        if (q.has("desc") && !same(n.getContentDescription() == null ? "" : n.getContentDescription().toString(), q.optString("desc"), exact)) return false;
        if (q.has("id")) {
            String id = n.getViewIdResourceName();
            String want = q.optString("id");
            if (id == null || !(id.equals(want) || id.endsWith(":id/" + want))) return false;
        }
        if (q.has("class") && (n.getClassName() == null || !n.getClassName().toString().equals(q.optString("class")))) return false;
        if (q.has("package") && (n.getPackageName() == null || !n.getPackageName().toString().equals(q.optString("package")))) return false;
        if (q.has("clickable") && n.isClickable() != q.optBoolean("clickable")) return false;
        if (q.has("checked") && (!n.isCheckable() || n.isChecked() != q.optBoolean("checked"))) return false;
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
        for (AccessibilityWindowInfo w : windows(q)) {
            AccessibilityNodeInfo root = w.getRoot();
            if (root != null) collect(root, "w" + w.getId() + ":", c, out, cap, budget);
            if (out.size() >= cap) break;
        }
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

    private static void collect(AccessibilityNodeInfo n, String path, Query c, List<Match> out, int max, int[] budget) {
        if (out.size() >= max || budget[0]-- <= 0) return;
        sawNode(n);
        if (matches(n, c.local)) {
            Match m = new Match(n, path);
            if (related(m, c)) out.add(m);
        }
        for (int i = 0; i < n.getChildCount() && out.size() < max; i++) {
            AccessibilityNodeInfo k = n.getChild(i);
            if (k != null) collect(k, path + (path.endsWith(":") ? "" : ".") + i, c, out, max, budget);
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
        if (!selector(p)) throw new Server.Failure("bad_params", "give at least one of role, name, text, desc, id, class, package, inside, has, near, above, below, leftOf, rightOf");
        int limit = Math.min(p.optInt("limit", 20), MAX_MATCHES);
        boolean before = web;
        List<Match> ms = search(p, limit);
        if (web && !before) ms = search(p, limit);
        JSONArray a = new JSONArray();
        for (Match m : ms) a.put(describe(m.node, m.ref));
        return new JSONObject().put("matches", a);
    }

    private static Match ready(JSONObject p, long deadline) throws Exception {
        if (p.has("ref")) return resolve(p.getString("ref"));
        if (!selector(p)) throw new Server.Failure("bad_params", "give ref or a selector");
        int index = p.optInt("index", 0);
        Rect last = null;
        for (;;) {
            List<Match> ms = search(p, index + 1);
            if (ms.size() > index) {
                Match m = ms.get(index);
                m.node.refresh();
                Rect r = new Rect();
                m.node.getBoundsInScreen(r);
                if (m.node.isEnabled() && !r.isEmpty() && r.equals(last)) return m;
                last = r;
            } else {
                last = null;
            }
            if (SystemClock.uptimeMillis() > deadline) throw new Server.Failure("timeout", "no visible, enabled and settled element matches");
            SystemClock.sleep(100);
        }
    }

    static JSONObject waitFor(JSONObject p) throws Exception {
        if (!selector(p)) throw new Server.Failure("bad_params", "give a selector");
        long deadline = SystemClock.uptimeMillis() + Math.min(p.optLong("timeoutMs", 5000), 60000);
        boolean gone = p.optBoolean("gone", false);
        for (;;) {
            List<Match> ms = search(p, 1);
            if (gone && ms.isEmpty()) return new JSONObject();
            if (!gone && !ms.isEmpty()) return new JSONObject().put("match", describe(ms.get(0).node, ms.get(0).ref));
            if (SystemClock.uptimeMillis() > deadline) throw new Server.Failure("timeout", gone ? "the element is still there" : "nothing matches");
            SystemClock.sleep(100);
        }
    }

    static JSONObject act(JSONObject p) throws Exception {
        Hwc.boost();
        String action = p.optString("action", "click");
        long deadline = SystemClock.uptimeMillis() + Math.min(p.optLong("timeoutMs", 5000), 60000);
        Match m = ready(p, deadline);
        AccessibilityNodeInfo n = m.node;
        boolean ok;
        String via = "accessibility";
        switch (action) {
            case "click":
            case "longClick": {
                int a = action.equals("click") ? AccessibilityNodeInfo.ACTION_CLICK : AccessibilityNodeInfo.ACTION_LONG_CLICK;
                AccessibilityNodeInfo target = n;
                while (target != null && !(action.equals("click") ? target.isClickable() : target.isLongClickable())) target = target.getParent();
                ok = target != null && target.performAction(a);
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
            default:
                throw new Server.Failure("bad_params", "action: click, longClick, tap, setText, clear, focus, scrollForward, scrollBackward, showOnScreen");
        }
        if (!ok) throw new Server.Failure("rejected", "the element refused " + action);
        return new JSONObject().put("ref", m.ref).put("via", via);
    }

    private static void tap(AccessibilityNodeInfo n, int ms) throws Exception {
        Rect r = new Rect();
        n.getBoundsInScreen(r);
        int display = n.getWindow() != null ? n.getWindow().getDisplayId() : 0;
        Input.tap(new JSONObject().put("display", display).put("x", r.centerX()).put("y", r.centerY()).put("ms", ms));
    }

    static JSONObject capture(JSONObject p) throws Exception {
        long deadline = SystemClock.uptimeMillis() + Math.min(p.optLong("timeoutMs", 5000), 60000);
        Match m = ready(p, deadline);
        Rect r = new Rect();
        m.node.getBoundsInScreen(r);
        int pad = Math.max(0, Math.min(p.optInt("pad", 0), 500));
        r.inset(-pad, -pad);
        int display = m.node.getWindow() != null ? m.node.getWindow().getDisplayId() : 0;
        Bitmap screen = Screenshots.capture(display);
        if (!r.intersect(0, 0, screen.getWidth(), screen.getHeight())) throw new Server.Failure("not_found", "the element is off screen");
        Bitmap b = Bitmap.createBitmap(screen, r.left, r.top, r.width(), r.height());
        int max = p.optInt("maxSize", 0);
        if (max > 0 && Math.max(b.getWidth(), b.getHeight()) > max) {
            float k = (float) max / Math.max(b.getWidth(), b.getHeight());
            b = Bitmap.createScaledBitmap(b, Math.max(1, Math.round(b.getWidth() * k)), Math.max(1, Math.round(b.getHeight() * k)), true);
        }
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        b.compress(Bitmap.CompressFormat.PNG, 100, out);
        return new JSONObject().put("ref", m.ref).put("display", display).put("bounds", bounds(r))
                .put("width", b.getWidth()).put("height", b.getHeight()).put("png", Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP));
    }

    static Bitmap screenshot() throws Exception {
        Bitmap b = ui().takeScreenshot();
        if (b == null) throw new Server.Failure("not_ready", "no screenshot of display 0");
        return b.getConfig() == Bitmap.Config.HARDWARE ? b.copy(Bitmap.Config.ARGB_8888, false) : b;
    }

    static boolean commitOnDisplay(int display, String text) throws Exception {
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
        if (!selector(p)) throw new Server.Failure("bad_params", "give a selector");
        int max = Math.min(p.optInt("maxScrolls", 20), 100);
        JSONObject sel = new JSONObject(p.toString()).put("visibleOnly", false);
        for (int i = 0; i <= max; i++) {
            List<Match> ms = search(sel, 1);
            if (!ms.isEmpty()) {
                Match m = ms.get(0);
                if (!m.node.isVisibleToUser()) m.node.performAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SHOW_ON_SCREEN.getId());
                m.node.refresh();
                if (m.node.isVisibleToUser()) return new JSONObject().put("match", describe(m.node, m.ref)).put("scrolls", i);
            }
            AccessibilityNodeInfo container = p.has("container") ? resolve(p.getString("container")).node : scrollable(p);
            if (container == null || !container.performAction(AccessibilityNodeInfo.ACTION_SCROLL_FORWARD)) break;
            SystemClock.sleep(300);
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
                    Rect r = new Rect();
                    n.getBoundsInScreen(r);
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
