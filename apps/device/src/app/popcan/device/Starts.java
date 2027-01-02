package app.popcan.device;

import android.app.ActivityManager;
import android.app.ApplicationExitInfo;
import android.app.TaskStackListener;
import android.content.ComponentName;
import android.content.Context;
import android.content.pm.ActivityInfo;
import android.os.SystemClock;
import android.util.Log;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import org.json.JSONArray;
import org.json.JSONObject;

/** Tells how the start of an app went, and takes the empty window away that Android may keep of one that ended. */
final class Starts {
    private static final int RECORDS = 16;

    private static final class Start {
        final Context context;
        final String key, pkg, process;
        final int user, uid, display;
        final StartVerdict verdict;

        Start(Context context, String pkg, String process, int user, int uid, int display, StartVerdict verdict) {
            this.context = context;
            this.key = user + ":" + pkg;
            this.pkg = pkg;
            this.process = process;
            this.user = user;
            this.uid = uid;
            this.display = display;
            this.verdict = verdict;
        }
    }

    private static final Map<String, Start> starts = new HashMap<>();
    private static boolean watching;

    private Starts() {}

    /** Called right before the start, so that the dead window of the last one is not taken away under the new one. */
    static void watch(Context c, ComponentName what, int user, int display) {
        String pkg = what.getPackageName();
        if (pkg.equals(c.getPackageName()) || pkg.equals("android")) return;
        try {
            Context as = Profiles.as(c, user);
            ActivityInfo a = as.getPackageManager().getActivityInfo(what, 0);
            Start s = new Start(as, pkg, a.processName == null ? pkg : a.processName, user, a.applicationInfo.uid, display,
                    new StartVerdict(System.currentTimeMillis(), SystemClock.elapsedRealtime(), a.processName == null ? pkg : a.processName, seen(front(c, display, c.getPackageName()))));
            synchronized (starts) {
                starts.put(s.key, s);
                if (watching) return;
                watching = true;
                listen(true);
            }
            Thread t = new Thread(() -> run(c), "popcan-starts");
            t.setDaemon(true);
            t.start();
        } catch (Exception e) {
            Log.w(App.TAG, "watch the start of " + pkg + ": " + e);
        }
    }

    /** Somebody did something on these displays. */
    static void touched(Set<Integer> displays) {
        long now = System.currentTimeMillis();
        synchronized (starts) {
            for (Start s : starts.values()) if (displays.contains(s.display)) s.verdict.touched(now);
        }
    }

    private static final TaskStackListener BROUGHT = new TaskStackListener() {
        @Override
        public void onActivityRestartAttempt(ActivityManager.RunningTaskInfo t, boolean home, boolean cleared, boolean visible) {
            synchronized (starts) {
                for (Start s : starts.values()) if (Browser.display(t) == s.display && !of(s, t)) s.verdict.brought(t.taskId);
            }
        }
    };

    private static void listen(boolean on) {
        try {
            Object atm = Class.forName("android.app.ActivityTaskManager").getMethod("getService").invoke(null);
            atm.getClass().getMethod(on ? "registerTaskStackListener" : "unregisterTaskStackListener", Class.forName("android.app.ITaskStackListener")).invoke(atm, BROUGHT);
        } catch (ReflectiveOperationException e) {
            Log.w(App.TAG, "listen to the tasks: " + e);
        }
    }

    private static void run(Context c) {
        for (;;) {
            SystemClock.sleep(StartVerdict.EVERY_MS);
            List<Start> now;
            synchronized (starts) {
                if (starts.isEmpty()) {
                    watching = false;
                    listen(false);
                    return;
                }
                now = new ArrayList<>(starts.values());
            }
            for (Start s : now) {
                boolean over;
                try {
                    over = step(c, s);
                } catch (Exception x) {
                    Log.w(App.TAG, "the start of " + s.pkg + ": " + x);
                    over = true;
                }
                if (!over) continue;
                synchronized (starts) {
                    starts.remove(s.key, s);
                }
            }
        }
    }

    private static boolean step(Context c, Start s) throws Exception {
        boolean shown = alive(c, s, top(c, s));
        List<StartVerdict.Exit> exits = shown ? List.of() : exits(s);
        StartVerdict.Step step;
        synchronized (starts) {
            step = s.verdict.step(SystemClock.elapsedRealtime(), shown, exits);
        }
        switch (step) {
            case STARTED:
                Server.emit("apps.started", told(s));
                return false;
            case CLOSED:
                StartVerdict.Exit e = s.verdict.exit(exits);
                if (!StartVerdict.itself(e.reason) || !passedOn(c, s)) closed(c, s, e);
                return true;
            case OVER:
                return true;
            default:
                return false;
        }
    }

    private static JSONObject told(Start s) throws Exception {
        JSONObject o = new JSONObject().put("package", s.pkg).put("display", s.display);
        return s.user == 0 ? o : o.put("user", s.user);
    }

    private static boolean of(Start s, ActivityManager.RunningTaskInfo t) {
        return Browser.user(t) == s.user && Browser.display(t) == s.display && t.topActivity != null && s.pkg.equals(t.topActivity.getPackageName());
    }

    /** The process of the window the app shows, or of the activity that was started while it shows none. */
    private static String top(Context c, Start s) {
        ActivityManager.RunningTaskInfo first = null;
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            if (!of(s, t)) continue;
            if (t.isVisible()) return process(s, t);
            if (first == null) first = t;
        }
        return first == null ? s.process : process(s, first);
    }

    private static String process(Start s, ActivityManager.RunningTaskInfo t) {
        try {
            ActivityInfo a = (ActivityInfo) t.getClass().getField("topActivityInfo").get(t);
            if (a != null && a.processName != null) return a.processName;
        } catch (ReflectiveOperationException e) {
            Log.w(App.TAG, "the window of " + s.pkg + ": " + e);
        }
        return s.process;
    }

    private static boolean alive(Context c, Start s, String process) {
        List<ActivityManager.RunningAppProcessInfo> all = c.getSystemService(ActivityManager.class).getRunningAppProcesses();
        if (all != null) for (ActivityManager.RunningAppProcessInfo p : all) if (p.uid == s.uid && p.processName.equals(process)) return true;
        return false;
    }

    private static List<StartVerdict.Exit> exits(Start s) {
        List<StartVerdict.Exit> out = new ArrayList<>();
        for (ApplicationExitInfo i : s.context.getSystemService(ActivityManager.class).getHistoricalProcessExitReasons(s.pkg, 0, RECORDS)) {
            if (i.getRealUid() == s.uid) out.add(new StartVerdict.Exit(i.getTimestamp(), i.getProcessName(), i.getPid(), i.getReason(), i.getImportance(), i.getStatus()));
        }
        return out;
    }

    private static void closed(Context c, Start s, StartVerdict.Exit e) throws Exception {
        List<String> chain = StartVerdict.crashed(e.reason) ? chain(s, e) : List.of();
        JSONObject o = told(s).put("kind", StartVerdict.kind(e.reason, chain)).put("afterMs", Math.max(0, e.at - s.verdict.began)).put("status", e.status);
        String error = StartVerdict.error(chain, Starts::platform);
        if (error != null) o.put("error", error).put("own", StartVerdict.own(chain, Starts::platform) != null);
        synchronized (starts) {
            if (starts.get(s.key) != s) return;
            o.put("cleared", clear(c, s));
        }
        Server.emit("apps.ended", o);
    }

    private static ActivityManager.RunningTaskInfo front(Context c, int display, String but) {
        ActivityManager.RunningTaskInfo front = null;
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            if (Browser.display(t) != display || t.topActivity == null || t.topActivity.getPackageName().equals(but)) continue;
            if (front == null || Browser.used(t) > Browser.used(front)) front = t;
        }
        return front;
    }

    private static StartVerdict.Front seen(ActivityManager.RunningTaskInfo t) {
        return t == null ? null : new StartVerdict.Front(t.taskId, t.numActivities, t.topActivity.flattenToString());
    }

    /** Another app is in front, and this one opened it before it left. */
    private static boolean passedOn(Context c, Start s) {
        ActivityManager.RunningTaskInfo front = front(c, s.display, null);
        if (front == null || of(s, front) || front.topActivity.getPackageName().equals(c.getPackageName())) return false;
        synchronized (starts) {
            return s.verdict.passedOn(seen(front));
        }
    }

    private static List<String> chain(Start s, StartVerdict.Exit e) {
        try {
            JSONArray l = DataHelper.call(new JSONObject().put("op", "logs").put("uids", new JSONArray().put(s.uid)).put("pid", e.pid)
                    .put("buffers", new JSONArray().put("crash")).put("tags", new JSONArray().put("AndroidRuntime")).put("since", Math.max(1, s.verdict.began - 1000)), 5000).optJSONArray("entries");
            StringBuilder log = new StringBuilder();
            for (int i = 0; l != null && i < l.length(); i++) log.append(l.getJSONObject(i).optString("message")).append('\n');
            return StartVerdict.chain(log.toString());
        } catch (Exception x) {
            Log.w(App.TAG, "the crash of " + s.pkg + ": " + x);
            return List.of();
        }
    }

    private static boolean platform(String name) {
        try {
            Class.forName(name, false, Context.class.getClassLoader());
            return true;
        } catch (ClassNotFoundException | LinkageError e) {
            return false;
        }
    }

    /** Android may call a dead window invisible although it hides the rest of its display: the task used last is in front. */
    private static boolean clear(Context c, Start s) {
        ActivityManager.RunningTaskInfo own = null;
        long others = 0;
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            if (Browser.display(t) != s.display) continue;
            if (!of(s, t)) others = Math.max(others, Browser.used(t));
            else if (own == null || Browser.used(t) > Browser.used(own)) own = t;
        }
        return own != null && Browser.used(own) >= others && !alive(c, s, process(s, own)) && Browser.removeTask(own.taskId);
    }
}
