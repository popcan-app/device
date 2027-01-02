package app.popcan.device;

import android.app.ActivityManager;
import android.app.ActivityOptions;
import android.app.TaskInfo;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.Uri;
import android.os.Bundle;
import android.os.Process;
import android.os.SystemClock;
import android.util.Log;
import android.view.Display;
import java.io.BufferedReader;
import java.io.FileReader;
import java.io.IOException;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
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
    private static final String OURS = "popcan-window", OWNERS = "popcan-owner";
    private static final Object opening = new Object();
    private static final long WATCH_MS = 1000, OPEN_MS = 7000, FRONT_MS = 1500;
    private static final int STOP_TRIES = 20;
    private static Set<Integer> closable;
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
            if (t.topActivity != null && pkg.equals(t.topActivity.getPackageName()) && !Displays.hidden(display(t))) return display(t);
        }
        Integer d = lastDisplay.get(pkg);
        return d != null ? d : fallback;
    }

    static int display(TaskInfo t) {
        try {
            return t.getClass().getField("displayId").getInt(t);
        } catch (Exception e) {
            return 0;
        }
    }

    static int user(TaskInfo t) {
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
        return open(c, display, src, from, newWindow, "");
    }

    static JSONObject open(Context c, int display, Intent src, String from, boolean newWindow, String session) throws Exception {
        Agents.app(CHROMIUM);
        String slot = Sessions.slot(c, session);
        Intent i = intent(c, src, from, slot);
        boolean owners = !Agents.asking() && !newWindow && (from == null || display == Display.DEFAULT_DISPLAY);
        Integer task = newWindow ? null : window(c, display, slot);
        boolean created = false;
        if (task == null) {
            synchronized (opening) {
                i.putExtra(EXTRA_SLOT, slot = Sessions.slot(c, session));
                task = newWindow ? null : window(c, display, slot);
                if (task == null) {
                    task = create(c, display, i, !owners, slot, true);
                    created = task != null;
                }
                if (task == null) {
                    task = BrowserWindows.newest(of(c, slot), display, false);
                    if (task == null) throw new Server.Failure("too_many_windows", "Chromium takes no more windows and none of them may be closed");
                    if (mayClose(c, task)) {
                        windows.put(display, task);
                        watch(c);
                    }
                }
            }
        }
        if (!created) {
            if (owners) disown(c, task);
            i.setIdentifier(mark(mayClose(c, task), slot));
            ActivityOptions o = ActivityOptions.makeBasic();
            ActivityOptions.class.getMethod("setLaunchTaskId", int.class).invoke(o, task);
            c.startActivity(i, o.toBundle());
        }
        JSONObject r = new JSONObject().put("display", display).put("taskId", task).put("created", created);
        if (!session.isEmpty()) r.put("session", session);
        JSONObject ev = new JSONObject(r.toString()).put("url", i.getData().toString());
        if (from != null) ev.put("from", from);
        Server.emit("browser.opened", ev);
        return r;
    }

    private static Intent intent(Context c, Intent src, String from, String slot) {
        Uri data = src.getData() != null ? src.getData() : Uri.parse("about:blank");
        Intent i = new Intent(Intent.ACTION_VIEW, data).setComponent(WINDOW);
        Bundle extras = src.getExtras();
        if (extras != null) i.putExtras(extras);
        i.putExtra(APP_ID, from != null ? from : c.getPackageName());
        i.putExtra(EXTRA_SLOT, slot);
        if (from != null) i.putExtra(Intent.EXTRA_REFERRER, Uri.parse("android-app://" + from));
        i.setFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_NEW_DOCUMENT);
        return i;
    }

    // Android drops the extras of a task's intent and keeps the identifier, so that names the profile of a window.
    private static String mark(boolean ours, String slot) {
        if (slot.equals(SessionNames.SHARED)) return ours ? OURS : null;
        return (ours ? OURS : OWNERS) + "/" + slot;
    }

    private static String slot(TaskInfo t) {
        String id = t.baseIntent.getIdentifier();
        return id != null && (id.startsWith(OURS + "/") || id.startsWith(OWNERS + "/")) ? id.substring(id.indexOf('/') + 1) : SessionNames.SHARED;
    }

    @SuppressWarnings("deprecation")
    private static List<BrowserWindows.Window> of(Context c, String slot) {
        ActivityManager am = c.getSystemService(ActivityManager.class);
        List<TaskInfo> tasks = new ArrayList<>(am.getRecentTasks(1000, ActivityManager.RECENT_WITH_EXCLUDED));
        tasks.addAll(am.getRunningTasks(1000));
        Set<Integer> ids = new HashSet<>();
        for (TaskInfo t : tasks) if (isWindow(t) && slot(t).equals(slot)) ids.add(t.taskId);
        List<BrowserWindows.Window> out = all(c);
        out.removeIf(w -> !ids.contains(w.id));
        return out;
    }

    private static Integer window(Context c, int display, String slot) {
        Integer t = window(c, display);
        List<BrowserWindows.Window> of = of(c, slot);
        if (t != null) for (BrowserWindows.Window w : of) if (w.id == t) return t;
        if (t == null && slot.equals(SessionNames.SHARED)) return null;
        t = BrowserWindows.newest(of, display, true);
        if (t == null) return null;
        windows.put(display, t);
        watch(c);
        return t;
    }

    /** Puts the window of a session before a window of another one: what is tapped has to be the page that was asked for. */
    static void front(Context c, int display, String slot) {
        if (over(c, display, slot) == null) return;
        Integer task = BrowserWindows.newest(of(c, slot), display, false);
        if (task == null) return;
        c.getSystemService(ActivityManager.class).moveTaskToFront(task, 0);
        for (long until = SystemClock.uptimeMillis() + FRONT_MS; over(c, display, slot) != null && SystemClock.uptimeMillis() < until; ) SystemClock.sleep(50);
    }

    /** The window of another session that is in front on the display, null when there is none. */
    private static Integer over(Context c, int display, String slot) {
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            if (display(t) == display && t.isVisible()) return isWindow(t) && !slot(t).equals(slot) ? t.taskId : null;
        }
        return null;
    }

    static int openQuiet(Context c, int display, String session) throws Exception {
        synchronized (opening) {
            String slot = Sessions.slot(c, session);
            Intent i = intent(c, new Intent(), null, slot).addFlags(Intent.FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS);
            Integer task = create(c, display, i, true, slot, false);
            if (task == null) throw new Server.Failure("too_many_windows", "Chromium takes no more windows and none of them may be closed");
            return task;
        }
    }

    static void closeQuiet(Context c, int task) {
        removeTask(task);
        disown(c, task);
    }

    static boolean running(Context c, int task) {
        return started(c) && chromiumTasks(c, -1).contains(task);
    }

    static boolean shown(Context c) {
        for (BrowserWindows.Window w : all(c)) if (w.visible && !Displays.hidden(w.display)) return true;
        return false;
    }

    /** Closes the windows of a profile once nothing can open another one in it. */
    static void retire(Context c, String slot, Runnable retired) {
        synchronized (opening) {
            retired.run();
            for (BrowserWindows.Window w : of(c, slot)) close(c, w.display, w.id);
        }
    }

    /** Runs the job when Chromium has no window, with its waiting process ended first; does nothing otherwise. */
    static void whileStopped(Context c, Runnable job) {
        synchronized (opening) {
            if (!chromiumTasks(c, -1).isEmpty()) return;
            for (int i = 0; started(c); i++) {
                if (i == STOP_TRIES) return;
                c.getSystemService(ActivityManager.class).killBackgroundProcesses(CHROMIUM);
                SystemClock.sleep(100);
            }
            job.run();
        }
    }

    private static Integer create(Context c, int display, Intent src, boolean ours, String slot, boolean routed) throws Exception {
        Intent i = new Intent(src).addFlags(Intent.FLAG_ACTIVITY_MULTIPLE_TASK).putExtra(PREFER_NEW, true);
        i.setIdentifier(mark(ours, slot));
        if (!started(c)) Sessions.delete(c);
        int limit = BrowserWindows.limit(memoryKb());
        if (ours) limit -= BrowserWindows.spare(limit);
        for (int attempt = 0; attempt < 2; attempt++) {
            List<BrowserWindows.Window> all = all(c);
            List<Integer> close = BrowserWindows.room(all, kept(c), attempt == 0 ? limit : Math.min(limit, all.size()));
            if (attempt > 0 && all.isEmpty()) throw new Server.Failure("rejected", "Chromium opened no window on display " + display);
            if (close == null) return null;
            makeRoom(c, close);
            BrowserWindows.Arrival arrival = new BrowserWindows.Arrival(chromiumTasks(c, display));
            c.startActivity(i, ActivityOptions.makeBasic().setLaunchDisplayId(display).toBundle());
            long until = SystemClock.uptimeMillis() + OPEN_MS;
            for (boolean late = false; !late && !arrival.refused(); ) {
                SystemClock.sleep(100);
                late = SystemClock.uptimeMillis() >= until;
                Integer task = arrival.stays(chromiumTasks(c, display), started(c), SystemClock.uptimeMillis());
                if (task == null && late) task = arrival.newest();
                if (task == null) continue;
                if (ours) own(c, task);
                if (!routed) return task;
                windows.put(display, task);
                watch(c);
                return task;
            }
            if (!arrival.refused()) throw new Server.Failure("rejected", "Chromium opened no window on display " + display);
        }
        return null;
    }

    private static Set<Integer> kept(Context c) {
        return BrowserWindows.kept(of(c, SessionNames.SHARED), windows.values());
    }

    private static void makeRoom(Context c, List<Integer> close) {
        for (int t : close) {
            Log.i(App.TAG, "browser window " + t + " makes room for a new one");
            removeTask(t);
            disown(c, t);
        }
    }

    /** Windows opened in Chromium itself ask nobody for room, so it is made behind them. */
    private static void keepSpare(Context c) {
        if (closable(c).isEmpty()) return;
        int limit = BrowserWindows.limit(memoryKb());
        List<BrowserWindows.Window> all = all(c);
        makeRoom(c, BrowserWindows.idle(all, kept(c), all.size() - limit + BrowserWindows.spare(limit)));
    }

    private static boolean started(Context c) {
        List<ActivityManager.RunningAppProcessInfo> all = c.getSystemService(ActivityManager.class).getRunningAppProcesses();
        if (all != null) for (ActivityManager.RunningAppProcessInfo p : all) if (CHROMIUM.equals(p.processName)) return true;
        return false;
    }

    private static long memoryKb() {
        try (BufferedReader in = new BufferedReader(new FileReader("/proc/meminfo"))) {
            for (String line = in.readLine(); line != null; line = in.readLine()) {
                if (line.startsWith("MemTotal:")) return Long.parseLong(line.replaceAll("[^0-9]", ""));
            }
        } catch (IOException | NumberFormatException e) {
            Log.w(App.TAG, "memory: " + e);
        }
        return 0;
    }

    private static boolean isWindow(TaskInfo t) {
        ComponentName n = t.baseActivity != null ? t.baseActivity : t.baseIntent.getComponent();
        return user(t) == 0 && n != null && CHROMIUM.equals(n.getPackageName())
                && (n.equals(WINDOW) || n.getClassName().equals("com.google.android.apps.chrome.Main"));
    }

    static long used(TaskInfo t) {
        try {
            return TaskInfo.class.getField("lastActiveTime").getLong(t);
        } catch (Exception e) {
            return 0;
        }
    }

    @SuppressWarnings("deprecation")
    private static List<BrowserWindows.Window> all(Context c) {
        ActivityManager am = c.getSystemService(ActivityManager.class);
        Set<Integer> ours = closable(c);
        Map<Integer, BrowserWindows.Window> out = new TreeMap<>();
        for (ActivityManager.RecentTaskInfo t : am.getRecentTasks(1000, ActivityManager.RECENT_WITH_EXCLUDED)) {
            if (isWindow(t)) out.put(t.taskId, new BrowserWindows.Window(t.taskId, display(t), false, false, ours(ours, t), used(t)));
        }
        for (ActivityManager.RunningTaskInfo t : am.getRunningTasks(1000)) {
            if (isWindow(t)) out.put(t.taskId, new BrowserWindows.Window(t.taskId, display(t), true, t.isVisible(), ours(ours, t), used(t)));
        }
        return new ArrayList<>(out.values());
    }

    // Task ids start again with Android, so the window has to carry the mark too.
    private static boolean ours(Set<Integer> ours, TaskInfo t) {
        String id = t.baseIntent.getIdentifier();
        return ours.contains(t.taskId) && id != null && (id.equals(OURS) || id.startsWith(OURS + "/"));
    }

    private static boolean mayClose(Context c, int task) {
        for (BrowserWindows.Window w : all(c)) if (w.id == task) return w.closable;
        return false;
    }

    private static synchronized Set<Integer> closable(Context c) {
        if (closable == null) {
            closable = new HashSet<>();
            for (String id : prefs(c).getStringSet("closable", Set.of())) closable.add(Integer.valueOf(id));
        }
        return new HashSet<>(closable);
    }

    private static synchronized void own(Context c, int task) {
        Set<Integer> live = new HashSet<>();
        for (BrowserWindows.Window w : all(c)) live.add(w.id);
        closable.retainAll(live);
        closable.add(task);
        save(c);
    }

    private static synchronized void disown(Context c, int task) {
        if (closable(c).contains(task) && closable.remove(task)) save(c);
    }

    private static void save(Context c) {
        Set<String> ids = new HashSet<>();
        for (int id : closable) ids.add(String.valueOf(id));
        prefs(c).edit().putStringSet("closable", ids).apply();
    }

    private static SharedPreferences prefs(Context c) {
        return c.getSharedPreferences("browser", Context.MODE_PRIVATE);
    }

    /** The owner's own touch or key on a display: the window in front is theirs from then on. */
    static void touched(Context c, int display) {
        if (closable(c).isEmpty()) return;
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            if (display(t) == display && t.isVisible()) {
                disown(c, t.taskId);
                return;
            }
        }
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
            Set<Integer> seen = Set.of();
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
                if (!live.equals(seen)) keepSpare(c);
                seen = live;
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
        if (t == null) t = BrowserWindows.newest(all(c), display, true);
        if (t != null) close(c, display, t);
    }

    static void closeAll(Context c, int display) {
        close(c, display);
        for (int t : chromiumTasks(c, display)) close(c, display, t);
    }

    private static void close(Context c, int display, int task) {
        if (windows.remove(display, task)) closed(display, task, "closed");
        removeTask(task);
        disown(c, task);
    }

    static boolean removeTask(int task) {
        try {
            Object atm = Class.forName("android.app.ActivityTaskManager").getMethod("getService").invoke(null);
            return (Boolean) atm.getClass().getMethod("removeTask", int.class).invoke(atm, task);
        } catch (Exception e) {
            Log.w(App.TAG, "close window " + task + ": " + e);
            return false;
        }
    }

    static JSONObject openCall(Context c, JSONObject p) throws Exception {
        int display = p.optInt("display", 0);
        if (!Displays.exists(c, display)) throw new Server.Failure("not_found", "no display " + display);
        String url = p.has("url") ? Limits.text(p, "url") : "about:blank";
        return open(c, display, new Intent(Intent.ACTION_VIEW, Uri.parse(url)), null, p.optBoolean("newWindow"), Sessions.asked(p));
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
            if (Displays.hidden(d)) continue;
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
            if (one && d != want || Displays.hidden(d)) continue;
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
