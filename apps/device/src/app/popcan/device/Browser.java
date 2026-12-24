package app.popcan.device;

import android.app.ActivityManager;
import android.app.ActivityOptions;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.os.Process;
import android.os.SystemClock;
import android.util.Log;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.Executor;
import java.util.function.Consumer;
import org.json.JSONArray;
import org.json.JSONObject;

final class Browser {
    static final String CHROMIUM = "org.chromium.chrome";
    static final ComponentName WINDOW = new ComponentName(CHROMIUM, "org.chromium.chrome.browser.ChromeTabbedActivity");
    static final ComponentName DISPATCHER = new ComponentName(CHROMIUM, "com.google.android.apps.chrome.IntentDispatcher");
    private static final String PREFER_NEW = "com.android.chrome.prefer_new";
    private static final String APP_ID = "com.android.browser.application_id";
    private static final String EXTRA_SLOT = "app.popcan.browser.SLOT";

    private static final Map<Integer, Integer> windows = new ConcurrentHashMap<>();
    private static final Map<String, Integer> lastDisplay = new ConcurrentHashMap<>();
    private static final long WATCH_MS = 1000;
    private static boolean watching;

    private Browser() {}

    static void start(Context c) {
        new Thread(() -> claimRole(c), "popcan-browser-role").start();
    }

    private static void claimRole(Context c) {
        try {
            Object rm = c.getSystemService(Class.forName("android.app.role.RoleManager"));
            Executor direct = Runnable::run;
            Consumer<Boolean> done = ok -> {
                if (!ok) Log.w(App.TAG, "browser role not granted");
            };
            rm.getClass().getMethod("addRoleHolderAsUser", String.class, String.class, int.class, android.os.UserHandle.class, Executor.class, Consumer.class)
                    .invoke(rm, "android.app.role.BROWSER", c.getPackageName(), 0, Process.myUserHandle(), direct, done);
        } catch (Exception e) {
            Log.w(App.TAG, "browser role: " + e);
        }
    }

    static void sawApp(String pkg, int display) {
        if (pkg != null) lastDisplay.put(pkg, display);
    }

    static int displayOf(Context c, String pkg, int fallback) {
        if (pkg == null) return fallback;
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            if (t.topActivity != null && pkg.equals(t.topActivity.getPackageName())) return display(t);
        }
        Integer d = lastDisplay.get(pkg);
        return d != null ? d : fallback;
    }

    static int display(ActivityManager.RunningTaskInfo t) {
        try {
            return t.getClass().getField("displayId").getInt(t);
        } catch (Exception e) {
            return 0;
        }
    }

    static int user(ActivityManager.RunningTaskInfo t) {
        try {
            return t.getClass().getField("userId").getInt(t);
        } catch (Exception e) {
            return 0;
        }
    }

    static String topPackage(Context c, int display) {
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            if (display(t) == display && t.topActivity != null) return t.topActivity.getPackageName();
        }
        return null;
    }

    private static Set<Integer> chromiumTasks(Context c, int display) {
        Set<Integer> out = new HashSet<>();
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            ComponentName base = t.baseActivity;
            if (base != null && CHROMIUM.equals(base.getPackageName()) && (display < 0 || display(t) == display)) out.add(t.taskId);
        }
        return out;
    }

    private static Integer window(Context c, int display) {
        Integer t = windows.get(display);
        if (t == null) return null;
        if (chromiumTasks(c, display).contains(t)) return t;
        if (windows.remove(display, t)) closed(display, t, "gone");
        return null;
    }

    static JSONObject open(Context c, int display, Intent src, String from, boolean newWindow) throws Exception {
        return open(c, display, src, from, newWindow, null);
    }

    static JSONObject open(Context c, int display, Intent src, String from, boolean newWindow, String slot) throws Exception {
        Agents.app(CHROMIUM);
        String resolvedSlot = slot != null && !slot.isEmpty() ? slot : "display_" + display;
        Uri data = src.getData() != null ? src.getData() : Uri.parse("about:blank");
        Intent i = new Intent(Intent.ACTION_VIEW, data).setComponent(WINDOW);
        Bundle extras = src.getExtras();
        if (extras != null) i.putExtras(extras);
        i.putExtra(APP_ID, from != null ? from : c.getPackageName());
        i.putExtra(EXTRA_SLOT, resolvedSlot);
        if (from != null) i.putExtra(Intent.EXTRA_REFERRER, Uri.parse("android-app://" + from));
        i.setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_NEW_DOCUMENT);
        ActivityOptions o = ActivityOptions.makeBasic();
        Integer task = newWindow ? null : window(c, display);
        Set<Integer> before = chromiumTasks(c, display);
        if (task != null) {
            ActivityOptions.class.getMethod("setLaunchTaskId", int.class).invoke(o, task);
        } else {
            i.addFlags(Intent.FLAG_ACTIVITY_MULTIPLE_TASK).putExtra(PREFER_NEW, true);
            o.setLaunchDisplayId(display);
        }
        c.startActivity(i, o.toBundle());
        boolean created = task == null;
        if (created) {
            long until = SystemClock.uptimeMillis() + 5000;
            while (task == null && SystemClock.uptimeMillis() < until) {
                SystemClock.sleep(100);
                for (int t : chromiumTasks(c, display)) if (!before.contains(t)) task = t;
            }
            if (task == null) throw new Server.Failure("rejected", "Chromium opened no window on display " + display);
            windows.put(display, task);
            watch(c);
        }
        JSONObject r = new JSONObject().put("display", display).put("taskId", task).put("created", created).put("slot", resolvedSlot);
        JSONObject ev = new JSONObject(r.toString()).put("url", data.toString());
        if (from != null) ev.put("from", from);
        Server.emit("browser.opened", ev);
        return r;
    }

    static void tab(Context c, Intent src, String from, int display) {
        Intent i = new Intent(src).setComponent(DISPATCHER).setPackage(null);
        i.setFlags(src.getFlags() & ~(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK | Intent.FLAG_ACTIVITY_MULTIPLE_TASK)
                | Intent.FLAG_ACTIVITY_FORWARD_RESULT);
        if (from != null) i.putExtra(Intent.EXTRA_REFERRER, Uri.parse("android-app://" + from));
        c.startActivity(i, ActivityOptions.makeBasic().setLaunchDisplayId(display).toBundle());
    }

    private static synchronized void watch(Context c) {
        if (watching) return;
        watching = true;
        Thread t = new Thread(() -> {
            for (;;) {
                SystemClock.sleep(WATCH_MS);
                synchronized (Browser.class) {
                    if (windows.isEmpty()) {
                        watching = false;
                        return;
                    }
                }
                Set<Integer> live = chromiumTasks(c, -1);
                for (Map.Entry<Integer, Integer> e : windows.entrySet()) {
                    if (live.contains(e.getValue()) || !windows.remove(e.getKey(), e.getValue())) continue;
                    closed(e.getKey(), e.getValue(), "gone");
                }
            }
        }, "popcan-browser-watch");
        t.setDaemon(true);
        t.start();
    }

    private static void closed(int display, int task, String reason) {
        try {
            Server.emit("browser.closed", new JSONObject().put("display", display).put("taskId", task).put("reason", reason));
        } catch (org.json.JSONException ignored) {
        }
    }

    static void close(Context c, int display) {
        Integer t = window(c, display);
        if (t == null) return;
        if (!windows.remove(display, t)) return;
        closed(display, t, "closed");
        try {
            Object atm = Class.forName("android.app.ActivityTaskManager").getMethod("getService").invoke(null);
            atm.getClass().getMethod("removeTask", int.class).invoke(atm, t);
        } catch (Exception e) {
            Log.w(App.TAG, "close browser window " + t + ": " + e);
        }
    }

    static JSONObject openCall(Context c, JSONObject p) throws Exception {
        int display = p.optInt("display", 0);
        if (!Displays.exists(c, display)) throw new Server.Failure("not_found", "no display " + display);
        String url = p.has("url") ? Limits.text(p, "url") : "about:blank";
        String slot = null;
        if (p.has("slot") && !p.isNull("slot")) {
            slot = p.getString("slot");
            if (!slot.matches("[A-Za-z0-9_-]{1,32}")) throw new Server.Failure("bad_params", "slot: 1 to 32 ASCII letters, digits, - or _");
        }
        return open(c, display, new Intent(Intent.ACTION_VIEW, Uri.parse(url)), null, p.optBoolean("newWindow"), slot);
    }

    static JSONObject closeCall(Context c, JSONObject p) throws Exception {
        close(c, p.optInt("display", 0));
        return new JSONObject();
    }

    static JSONObject list(Context c) throws Exception {
        JSONArray a = new JSONArray();
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            if (t.baseActivity == null || !CHROMIUM.equals(t.baseActivity.getPackageName())) continue;
            int d = display(t);
            a.put(new JSONObject().put("display", d).put("taskId", t.taskId).put("routed", Integer.valueOf(t.taskId).equals(windows.get(d))));
        }
        return new JSONObject().put("windows", a);
    }

    static JSONObject tasks(Context c, JSONObject p) throws Exception {
        boolean one = p.has("display");
        int want = p.optInt("display", 0);
        JSONArray a = new JSONArray();
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            int d = display(t);
            if (one && d != want) continue;
            JSONObject o = new JSONObject().put("taskId", t.taskId).put("display", d);
            if (t.baseActivity != null) o.put("package", t.baseActivity.getPackageName()).put("component", t.baseActivity.flattenToShortString());
            if (t.topActivity != null) o.put("top", t.topActivity.flattenToShortString());
            int u = user(t);
            if (u != 0) o.put("user", u);
            a.put(o);
        }
        return new JSONObject().put("tasks", a);
    }
}
