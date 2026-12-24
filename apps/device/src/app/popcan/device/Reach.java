package app.popcan.device;

import android.app.ActivityManager;
import android.content.ComponentName;
import android.content.Context;
import android.content.SharedPreferences;
import android.os.Handler;
import android.os.HandlerThread;
import android.util.Log;
import java.lang.reflect.Proxy;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;
import java.util.TreeSet;
import org.json.JSONArray;
import org.json.JSONObject;

final class Reach {
    private static final int IMPORTANCE_FOREGROUND = 100;
    private static final long SETTLE_MS = 100, POLL_MS = 1000;

    private static Context context;
    private static Handler handler;
    private static String mode = ReachPolicy.OFF;
    private static Set<String> packages = new TreeSet<>(), exclude = new TreeSet<>();
    private static List<String> foreground = Collections.emptyList();
    private static ReachPolicy.Decision decision = ReachPolicy.decide(ReachPolicy.OFF, packages, exclude, foreground);
    private static String excluded;
    private static boolean watched, polling;
    private static JSONObject last;
    private static final Object updating = new Object();
    private static final Runnable update = Reach::update;
    private static final Runnable poll = Reach::poll;

    private Reach() {}

    static void start(Context c) {
        context = c;
        HandlerThread t = new HandlerThread("popcan-reach");
        t.start();
        handler = new Handler(t.getLooper());
        SharedPreferences sp = prefs();
        synchronized (Reach.class) {
            mode = sp.getString("mode", ReachPolicy.OFF);
            if (!ReachPolicy.mode(mode)) mode = ReachPolicy.OFF;
            packages = new TreeSet<>(sp.getStringSet("packages", Collections.emptySet()));
            exclude = new TreeSet<>(sp.getStringSet("exclude", Collections.emptySet()));
        }
        watched = watchForeground();
        handler.post(update);
    }

    private static SharedPreferences prefs() {
        return context.createDeviceProtectedStorageContext().getSharedPreferences("a11y", Context.MODE_PRIVATE);
    }

    static ComponentName component() {
        return new ComponentName(context, ReachService.class);
    }

    static synchronized ReachService bridge() {
        ReachService s = ReachService.instance;
        return decision.bridge ? s : null;
    }

    static synchronized Set<String> unread() {
        return exclude;
    }

    static synchronized String excludedForeground() {
        return excluded;
    }

    static synchronized JSONObject state() throws Exception {
        JSONObject o = new JSONObject().put("mode", mode).put("packages", new JSONArray(packages)).put("excludePackages", new JSONArray(exclude))
                .put("bridge", decision.bridge).put("service", ReachService.instance != null);
        if (decision.reason != null) o.put("reason", decision.reason);
        if (decision.pkg != null) o.put("package", decision.pkg);
        return o;
    }

    static JSONObject set(JSONObject p) throws Exception {
        String m;
        Set<String> pk, ex;
        synchronized (Reach.class) {
            m = p.has("mode") ? p.optString("mode", "") : mode;
            pk = p.has("packages") ? names(p, "packages") : packages;
            ex = p.has("excludePackages") ? names(p, "excludePackages") : exclude;
        }
        if (!ReachPolicy.mode(m)) throw new Server.Failure("bad_params", "mode: off, device or apps");
        prefs().edit().putString("mode", m).putStringSet("packages", new HashSet<>(pk)).putStringSet("exclude", new HashSet<>(ex)).commit();
        synchronized (Reach.class) {
            mode = m;
            packages = new TreeSet<>(pk);
            exclude = new TreeSet<>(ex);
        }
        update();
        return state();
    }

    private static Set<String> names(JSONObject p, String key) throws Exception {
        JSONArray a = p.optJSONArray(key);
        if (a == null || a.length() > ReachPolicy.MAX_PACKAGES) {
            throw new Server.Failure("bad_params", key + " must be an array of at most " + ReachPolicy.MAX_PACKAGES + " package names");
        }
        Set<String> out = new TreeSet<>();
        for (int i = 0; i < a.length(); i++) {
            String s = a.optString(i, null);
            if (!ReachPolicy.validPackage(s)) throw new Server.Failure("bad_params", key + "[" + i + "] is not a package name");
            out.add(s);
        }
        return out;
    }

    static void foregroundMayHaveChanged() {
        if (handler == null) return;
        handler.removeCallbacks(update);
        handler.postDelayed(update, SETTLE_MS);
    }

    static void serviceChanged() {
        if (handler != null) handler.post(Reach::announce);
        Ui.holdChanged(false);
    }

    private static List<String> foreground() {
        Set<String> out = new LinkedHashSet<>();
        try {
            for (ActivityManager.RunningTaskInfo t : context.getSystemService(ActivityManager.class).getRunningTasks(100)) {
                if (t.isVisible() && t.topActivity != null) out.add(t.topActivity.getPackageName());
            }
        } catch (Exception e) {
            Log.w(App.TAG, "reach: tasks", e);
        }
        return new ArrayList<>(out);
    }

    private static void update() {
        synchronized (updating) {
            apply();
        }
    }

    private static void apply() {
        List<String> fg = foreground();
        ReachPolicy.Decision d;
        String bank, wasBank;
        synchronized (Reach.class) {
            foreground = fg;
            d = ReachPolicy.decide(mode, packages, exclude, fg);
            decision = d;
            bank = ReachPolicy.excluded(exclude, fg);
            wasBank = excluded;
            excluded = bank;
        }
        Ui.enable(component(), d.bridge);
        if (bank == null ? wasBank != null : !bank.equals(wasBank)) UiStream.excludedChanged(bank);
        Ui.holdChanged(false);
        announce();
        schedulePoll();
    }

    private static void announce() {
        JSONObject st;
        try {
            st = state();
        } catch (Exception e) {
            return;
        }
        synchronized (Reach.class) {
            if (last != null && last.toString().equals(st.toString())) return;
            last = st;
        }
        Server.emit("a11y.changed", st);
    }

    private static synchronized boolean needsForeground() {
        return !exclude.isEmpty() || ReachPolicy.APPS.equals(mode);
    }

    private static void schedulePoll() {
        boolean want = !watched && needsForeground();
        synchronized (Reach.class) {
            if (want == polling) return;
            polling = want;
        }
        handler.removeCallbacks(poll);
        if (want) handler.postDelayed(poll, POLL_MS);
    }

    private static void poll() {
        synchronized (Reach.class) {
            if (!polling) return;
        }
        List<String> fg = foreground();
        boolean changed;
        synchronized (Reach.class) {
            changed = !fg.equals(foreground);
        }
        if (changed) update();
        handler.postDelayed(poll, POLL_MS);
    }

    private static boolean watchForeground() {
        try {
            Class<?> l = Class.forName("android.app.ActivityManager$OnUidImportanceListener");
            Object listener = Proxy.newProxyInstance(l.getClassLoader(), new Class<?>[] {l}, (self, m, args) -> {
                switch (m.getName()) {
                    case "hashCode":
                        return System.identityHashCode(self);
                    case "equals":
                        return self == args[0];
                    case "toString":
                        return "reach";
                    default:
                        foregroundMayHaveChanged();
                        return null;
                }
            });
            ActivityManager.class.getMethod("addOnUidImportanceListener", l, int.class)
                    .invoke(context.getSystemService(ActivityManager.class), listener, IMPORTANCE_FOREGROUND);
            return true;
        } catch (Exception e) {
            Log.w(App.TAG, "reach: no uid importance listener, polling tasks", e);
            return false;
        }
    }
}
