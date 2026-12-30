package app.popcan.device;

import android.app.ActivityManager;
import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;
import android.hardware.display.DisplayManager;
import android.net.LocalSocket;
import android.net.Uri;
import android.os.Build;
import android.os.SystemClock;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructPollfd;
import android.util.DisplayMetrics;
import android.view.Display;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.Semaphore;
import java.util.concurrent.TimeUnit;
import org.json.JSONArray;
import org.json.JSONObject;

final class Web {
    static final String SOCKET = "popcan.web";
    private static final int MAX_REPLY = 16 * 1024 * 1024;
    private static final int DEFAULT_TIMEOUT_MS = 10000;
    private static final int MAX_TIMEOUT_MS = 30000;
    private static final int FETCH_MS = 30_000, MAX_FETCH_MS = 120_000, MAX_FETCHES = 4;
    private static final Semaphore fetching = new Semaphore(MAX_FETCHES, true);

    private Web() {}

    static Server.Handler handler(App app, String method) {
        switch (method) {
            case "web.pages":
                return p -> pages(app, p);
            case "web.snapshot":
                return p -> forward("snapshot", p);
            case "web.html":
                return p -> p.optBoolean("clean", true) ? forward("snapshot", format(p, "html-clean")) : forward("html", p);
            case "web.markdown":
                return p -> forward("snapshot", format(p, "markdown"));
            case "web.text":
                return p -> forward("snapshot", format(p, "text"));
            case "web.links":
                return p -> forward("snapshot", format(p, "links"));
            case "web.images":
                return p -> forward("snapshot", format(p, "images"));
            case "web.dom":
                return p -> forward("dom", p);
            case "web.forms":
                return p -> forward("forms", p);
            case "web.fetch":
                return p -> fetch(app, p);
            case "web.navigate":
                return p -> navigate(app, p);
            case "web.cookies":
                return p -> forward("cookies", shared(p));
            case "web.cookies.clear":
                return p -> forward("cookies.clear", shared(p));
            case "web.storage":
                return p -> forward("storage", shared(p));
            case "web.storage.clear":
                return p -> forward("storage.clear", shared(p));
            default:
                return null;
        }
    }

    private static JSONObject navigate(App app, JSONObject p) throws Exception {
        String page = p.optString("page");
        JSONArray targets = page.startsWith("webview") ? null : forward("targets", new JSONObject()).optJSONArray("targets");
        for (int i = 0; targets != null && i < targets.length(); i++) {
            JSONObject t = targets.getJSONObject(i);
            if (!page.equals(t.optString("page")) || !t.has("displayId")) continue;
            Prints.acted(Set.of(t.getInt("displayId")));
            if (t.has("slot")) Browser.front(app, t.getInt("displayId"), t.getString("slot"));
        }
        int pid = AgentPolicy.processOf(page);
        List<ActivityManager.RunningAppProcessInfo> processes = pid < 0 ? null : app.getSystemService(ActivityManager.class).getRunningAppProcesses();
        if (processes != null) for (ActivityManager.RunningAppProcessInfo i : processes) if (i.pid == pid) Prints.acted(Agents.shownOn(app, i.uid));
        return forward("navigate", p);
    }

    private static JSONObject format(JSONObject p, String format) throws Exception {
        return new JSONObject(p.toString()).put("format", format);
    }

    private static JSONObject shared(JSONObject p) throws Exception {
        return new JSONObject(p.toString()).put("slot", SessionNames.SHARED);
    }

    static boolean fetches(Context c) {
        return marked(c, "app.popcan.browser.FETCH");
    }

    /** Whether Chromium deletes a profile while it runs. */
    static boolean deletes(Context c) {
        return marked(c, "app.popcan.browser.DELETE");
    }

    private static boolean marked(Context c, String mark) {
        try {
            ApplicationInfo ai = c.getPackageManager().getApplicationInfo(Browser.CHROMIUM, PackageManager.GET_META_DATA);
            return ai.metaData != null && ai.metaData.getInt(mark) == 1;
        } catch (PackageManager.NameNotFoundException e) {
            return false;
        }
    }

    private static JSONObject fetch(App app, JSONObject p) throws Exception {
        Agents.app(Browser.CHROMIUM);
        if (!fetches(app)) throw new Server.Failure("unsupported", "this browser sends no requests without a page");
        String session = Sessions.asked(p);
        JSONObject q = new JSONObject();
        for (String k : new String[] {"url", "method", "headers", "body", "allowHosts", "denyHosts", "maxBytes"}) if (p.has(k) && !p.isNull(k)) q.put(k, p.get(k));
        int asked = p.optInt("timeoutMs", 0);
        long until = SystemClock.uptimeMillis() + (asked > 0 ? Math.min(asked, MAX_FETCH_MS) : FETCH_MS);
        LocalSocket caller = Server.caller();
        while (!fetching.tryAcquire(200, TimeUnit.MILLISECONDS)) {
            if (left(caller)) throw new Server.Failure("timeout", "the caller left");
            remaining(until);
        }
        try {
            boolean quiet = !Browser.shown(app);
            if (!quiet) {
                try {
                    return send(app, q, session, until, caller);
                } catch (Server.Failure f) {
                    if (!f.code.equals("no_slot") || !session.isEmpty()) throw f;
                }
            }
            try (QuietWindow.Use w = QuietWindow.open(app, "")) {
                return send(app, q, session, until, caller);
            }
        } finally {
            fetching.release();
        }
    }

    private static JSONObject send(App app, JSONObject q, String session, long until, LocalSocket caller) throws Exception {
        String slot = Sessions.existing(app, session);
        if (slot == null) throw new Server.Failure("no_slot", "the browser has no session " + session + "; opening a page in it makes one");
        return forward("fetch", q.put("slot", slot).put("timeoutMs", remaining(until)), caller);
    }

    private static int remaining(long until) throws Server.Failure {
        long left = until - SystemClock.uptimeMillis();
        if (left <= 0) throw new Server.Failure("timeout", "the site did not answer in time");
        return (int) left;
    }

    private static boolean left(LocalSocket caller) throws ErrnoException {
        return caller != null && gone(poll(caller, 0));
    }

    private static boolean gone(StructPollfd p) {
        return (p.revents & (OsConstants.POLLHUP | OsConstants.POLLERR | OsConstants.POLLNVAL)) != 0;
    }

    private static StructPollfd poll(LocalSocket caller, int ms) throws ErrnoException {
        StructPollfd p = pollfd(caller, 0);
        Os.poll(new StructPollfd[] {p}, ms);
        return p;
    }

    private static StructPollfd pollfd(LocalSocket s, int events) {
        StructPollfd p = new StructPollfd();
        p.fd = s.getFileDescriptor();
        p.events = (short) events;
        return p;
    }

    private static void await(LocalSocket helper, LocalSocket caller, int ms) throws Exception {
        StructPollfd h = pollfd(helper, OsConstants.POLLIN), c = pollfd(caller, 0);
        if (Os.poll(new StructPollfd[] {h, c}, ms) == 0) throw new Server.Failure("timeout", "popcan-web did not answer");
        if (h.revents == 0 && gone(c)) throw new Server.Failure("timeout", "the caller left");
    }

    static JSONObject forward(String method, JSONObject params) throws Exception {
        return forward(method, params, null);
    }

    /** With a caller, the helper is let go as soon as the caller leaves. */
    private static JSONObject forward(String method, JSONObject params, LocalSocket caller) throws Exception {
        int timeout = Math.max(1000, Math.min(caller == null ? MAX_TIMEOUT_MS : MAX_FETCH_MS, params.optInt("timeoutMs", DEFAULT_TIMEOUT_MS)));
        JSONObject req = new JSONObject().put("id", 1).put("method", method).put("params", params);
        String line;
        try (LocalSocket s = new LocalSocket()) {
            try {
                Sockets.connect(s, SOCKET, android.os.Process.SHELL_UID);
            } catch (IOException e) {
                throw new Server.Failure("helper_unavailable", "popcan-web is not running");
            }
            s.setSoTimeout(timeout + 5000);
            OutputStream out = s.getOutputStream();
            out.write((req.toString() + "\n").getBytes(StandardCharsets.UTF_8));
            out.flush();
            if (caller != null) await(s, caller, timeout + 5000);
            line = readLine(new BufferedReader(new InputStreamReader(s.getInputStream(), StandardCharsets.UTF_8)));
        } catch (java.net.SocketTimeoutException e) {
            throw new Server.Failure("timeout", "popcan-web did not answer");
        }
        if (line == null) throw new Server.Failure("helper_unavailable", "popcan-web closed the connection");
        JSONObject rep = new JSONObject(line);
        if (!rep.optBoolean("ok")) {
            JSONObject err = rep.optJSONObject("error");
            throw new Server.Failure(err != null ? err.optString("code", "internal") : "internal", err != null ? err.optString("message") : "popcan-web failed");
        }
        JSONObject r = rep.optJSONObject("result");
        return r != null ? r : new JSONObject();
    }

    private static String readLine(BufferedReader in) throws IOException, Server.Failure {
        StringBuilder b = new StringBuilder();
        char[] buf = new char[65536];
        for (;;) {
            int n = in.read(buf);
            if (n < 0) return b.length() > 0 ? b.toString() : null;
            for (int i = 0; i < n; i++) {
                if (buf[i] == '\n') {
                    b.append(buf, 0, i);
                    return b.toString();
                }
            }
            b.append(buf, 0, n);
            if (b.length() > MAX_REPLY) throw new Server.Failure("too_large", "popcan-web answered more than 16 MiB");
        }
    }

    static boolean allWebViews(Context c) {
        if ("eng".equals(Build.TYPE) || "userdebug".equals(Build.TYPE)) return true;
        try {
            ApplicationInfo ai = c.getPackageManager().getApplicationInfo("com.android.webview", PackageManager.GET_META_DATA);
            return ai.metaData != null && ai.metaData.getBoolean("app.popcan.webview.SHELL_DEVTOOLS", false);
        } catch (Exception e) {
            return false;
        }
    }

    static JSONObject pages(App app, JSONObject p) throws Exception {
        JSONObject r = forward("targets", new JSONObject());
        JSONArray targets = r.optJSONArray("targets");
        if (targets == null) targets = new JSONArray();
        ActivityManager am = app.getSystemService(ActivityManager.class);
        Map<Integer, String> processes = new HashMap<>();
        List<ActivityManager.RunningAppProcessInfo> procs = am.getRunningAppProcesses();
        if (procs != null) {
            for (ActivityManager.RunningAppProcessInfo pi : procs) {
                if (pi.pkgList != null && pi.pkgList.length > 0) processes.put(pi.pid, pi.pkgList[0]);
            }
        }
        List<ActivityManager.RunningTaskInfo> tasks = am.getRunningTasks(100);
        Map<Long, Integer> windows = placed(targets) ? Map.of() : chromiumWindows(app, targets, tasks);
        boolean one = p.has("display");
        int want = p.optInt("display", 0);
        JSONArray out = new JSONArray();
        for (int i = 0; i < targets.length(); i++) {
            JSONObject t = targets.getJSONObject(i);
            if (!"page".equals(t.optString("type"))) continue;
            String socket = t.optString("browser");
            boolean webview = socket.startsWith("webview_devtools_remote_");
            JSONObject o = new JSONObject().put("page", t.optString("page")).put("kind", webview ? "webview" : "chromium").put("browser", socket)
                    .put("title", t.optString("title")).put("url", t.optString("url"));
            Integer display = null;
            String pkg;
            if (t.has("displayId")) display = t.getInt("displayId");
            if (webview) {
                int pid = t.optInt("pid");
                pkg = processes.get(pid);
                o.put("pid", pid);
                if (display == null) {
                    Set<Integer> ds = displaysOf(tasks, pkg);
                    if (ds.size() == 1) display = ds.iterator().next();
                    else if (ds.size() > 1) o.put("displays", new JSONArray(ds));
                }
            } else {
                pkg = Browser.CHROMIUM;
                if (t.has("windowId")) {
                    long w = t.getLong("windowId");
                    o.put("windowId", w);
                    if (display == null) display = windows.get(w);
                }
            }
            if (pkg != null) o.put("package", pkg);
            if (display != null && Displays.hidden(display)) continue;
            if (display != null) o.put("display", display);
            String slot = webview ? "" : t.optString("slot"), session = slot.isEmpty() ? "" : Sessions.name(app, slot);
            if (session == null) continue;
            if (!session.isEmpty()) o.put("session", session);
            if (t.has("attached")) o.put("attached", t.optBoolean("attached"));
            if (t.has("visible")) o.put("visible", t.optBoolean("visible"));
            if (one && (display == null || display != want)) continue;
            out.put(o);
        }
        return new JSONObject().put("pages", out).put("unreachable", r.optJSONArray("unreachable") != null ? r.getJSONArray("unreachable") : new JSONArray())
                .put("webviews", allWebViews(app) ? "all" : "debuggable");
    }

    /** Whether the browser itself told the display of each page; guessing it reads the screen of every display. */
    private static boolean placed(JSONArray targets) throws Exception {
        for (int i = 0; i < targets.length(); i++) {
            JSONObject t = targets.getJSONObject(i);
            if (t.has("windowId") && !t.has("displayId") && !t.optString("browser").startsWith("webview")) return false;
        }
        return true;
    }

    private static Set<Integer> displaysOf(List<ActivityManager.RunningTaskInfo> tasks, String pkg) {
        Set<Integer> out = new HashSet<>();
        if (pkg == null) return out;
        for (ActivityManager.RunningTaskInfo t : tasks) {
            boolean mine = t.topActivity != null && pkg.equals(t.topActivity.getPackageName())
                    || t.baseActivity != null && pkg.equals(t.baseActivity.getPackageName());
            if (mine) out.add(Browser.display(t));
        }
        return out;
    }

    private static Map<Long, Integer> chromiumWindows(Context c, JSONArray targets, List<ActivityManager.RunningTaskInfo> tasks) throws Exception {
        Map<Long, int[]> sizes = new HashMap<>();
        Map<Long, List<String>> urls = new HashMap<>();
        for (int i = 0; i < targets.length(); i++) {
            JSONObject t = targets.getJSONObject(i);
            if (!t.has("windowId") || t.optString("browser").startsWith("webview")) continue;
            long w = t.getLong("windowId");
            JSONArray b = t.optJSONArray("window");
            if (b != null && b.length() == 4) sizes.put(w, new int[] {b.getInt(2), b.getInt(3)});
            else sizes.putIfAbsent(w, new int[] {0, 0});
            urls.computeIfAbsent(w, k -> new ArrayList<>()).add(t.optString("url"));
        }
        List<int[]> chromium = new ArrayList<>();
        for (ActivityManager.RunningTaskInfo t : tasks) {
            if (t.baseActivity != null && Browser.CHROMIUM.equals(t.baseActivity.getPackageName())) chromium.add(new int[] {t.taskId, Browser.display(t)});
        }
        chromium.sort((a, b) -> Integer.compare(a[0], b[0]));
        DisplayManager dm = c.getSystemService(DisplayManager.class);
        Map<Long, Integer> out = new HashMap<>();
        List<Long> pending = new ArrayList<>(sizes.keySet());
        pending.sort(Long::compare);
        Map<Integer, List<Long>> byDisplay = new HashMap<>();
        for (long w : pending) {
            List<Integer> fits = new ArrayList<>();
            for (int[] task : chromium) {
                if (fits.contains(task[1])) continue;
                int[] dp = dpSize(dm.getDisplay(task[1]));
                int[] s = sizes.get(w);
                if (dp != null && Math.abs(dp[0] - s[0]) <= 2 && Math.abs(dp[1] - s[1]) <= 2) fits.add(task[1]);
            }
            if (fits.size() == 1) out.put(w, fits.get(0));
            else for (int d : fits) byDisplay.computeIfAbsent(d, k -> new ArrayList<>()).add(w);
        }
        for (Map.Entry<Integer, List<Long>> e : byDisplay.entrySet()) {
            String bar = urlBar(e.getKey());
            if (bar == null) continue;
            Long match = null;
            int matches = 0;
            for (long w : e.getValue()) {
                if (out.containsKey(w)) continue;
                for (String u : urls.get(w)) {
                    if (shows(bar, u)) {
                        match = w;
                        matches++;
                        break;
                    }
                }
            }
            if (matches == 1) out.put(match, e.getKey());
        }
        List<Long> left = new ArrayList<>();
        for (long w : pending) if (!out.containsKey(w)) left.add(w);
        List<Integer> free = new ArrayList<>();
        for (int[] task : chromium) if (!out.containsValue(task[1]) && !free.contains(task[1])) free.add(task[1]);
        if (left.size() == 1 && free.size() == 1) out.put(left.get(0), free.get(0));
        return out;
    }

    private static int[] dpSize(Display d) {
        if (d == null) return null;
        DisplayMetrics m = new DisplayMetrics();
        d.getRealMetrics(m);
        if (m.density <= 0) return null;
        return new int[] {(int) Math.ceil(m.widthPixels / m.density), (int) Math.ceil(m.heightPixels / m.density)};
    }

    private static String urlBar(int display) {
        try {
            Agents.readable(display);
            JSONObject q = new JSONObject().put("id", Browser.CHROMIUM + ":id/url_bar").put("package", Browser.CHROMIUM).put("display", display).put("limit", 1);
            JSONArray m = Ui.find(q).optJSONArray("matches");
            if (m == null || m.length() == 0) return null;
            String text = m.getJSONObject(0).optString("text");
            return text.isEmpty() ? null : text.toLowerCase(Locale.ROOT);
        } catch (Exception e) {
            return null;
        }
    }

    static boolean shows(String bar, String url) {
        Uri u = Uri.parse(url);
        String host = u.getHost();
        if (host == null) return false;
        String bare = bar.replaceFirst("^[a-z]+://", "").replaceFirst("^www\\.", "");
        String h = host.toLowerCase(Locale.ROOT).replaceFirst("^www\\.", "");
        return bare.equals(h) || bare.startsWith(h + "/") || bare.startsWith(h + ":");
    }
}
