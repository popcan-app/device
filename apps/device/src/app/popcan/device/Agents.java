package app.popcan.device;

import android.app.ActivityManager;
import android.content.ComponentName;
import android.view.accessibility.AccessibilityNodeInfo;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collection;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import org.json.JSONArray;
import org.json.JSONObject;

/** Calls the server makes for an agent or a skill: refused for the apps the owner keeps from them, and without sensitive content. */
final class Agents {
    private static final ThreadLocal<Boolean> asking = new ThreadLocal<>(), reading = new ThreadLocal<>();
    private static final ThreadLocal<Integer> typing = new ThreadLocal<>();

    private Agents() {}

    static boolean asking() {
        return Boolean.TRUE.equals(asking.get());
    }

    static JSONObject handle(App app, String method, JSONObject p, Server.Handler h) throws Exception {
        if (AgentPolicy.ownerOnly(method)) throw new Server.Failure("rejected", method + " is not for agents");
        asking.set(true);
        try {
            int display = AgentPolicy.display(method, integer(p, "display"), integer(p, "id"));
            if (!Reach.unread().isEmpty()) {
                named(app, method, p);
                if (display != AgentPolicy.NOWHERE) screen(display);
            }
            JSONObject r = h.handle(p);
            if (Reach.unread().isEmpty()) return r;
            if (AgentPolicy.reads(method)) screen(display);
            return filter(app, method, r);
        } finally {
            asking.remove();
            typing.remove();
        }
    }

    /** The owner's own calls: only what reads an app is held to the list. */
    static JSONObject owner(String method, JSONObject p, Server.Handler h) throws Exception {
        if (!AgentPolicy.readsForOwner(method) || Reach.unread().isEmpty()) return h.handle(p);
        reading.set(true);
        try {
            int display = AgentPolicy.display(method, integer(p, "display"), integer(p, "id"));
            screen(display);
            JSONObject r = h.handle(p);
            if (AgentPolicy.reads(method)) screen(display);
            return r;
        } finally {
            reading.remove();
        }
    }

    private static boolean guarded() {
        return asking() || Boolean.TRUE.equals(reading.get());
    }

    private static Integer integer(JSONObject p, String key) {
        return p.opt(key) instanceof Number ? (Integer) p.optInt(key) : null;
    }

    private static void named(App app, String method, JSONObject p) throws Exception {
        if (p.has("package")) app(p.optString("package"));
        if (method.startsWith("ime.")) typing(app);
        if (method.startsWith("browser.")) app(Browser.CHROMIUM);
        if (method.startsWith("notifications.") && p.has("key")) apps(AgentPolicy.ofKey(p.optString("key")));
        if (method.startsWith("files.")) {
            for (String k : new String[] {"path", "from", "to"}) {
                if (!p.has(k)) continue;
                for (String pkg : Reach.unread()) if (AgentPolicy.inFolder(method, p.optString(k), pkg)) throw refusal(pkg);
            }
        }
        if (method.startsWith("web.") && !method.equals("web.pages")) {
            apps(webApps(app, AgentPolicy.page(p.optString("page"), p.optString("target"), p.optString("browser"))));
        }
    }

    private static void typing(App app) throws Exception {
        app(Ime.editorPackage());
        int uid = Ime.boundUid();
        typing.set(uid);
        apps(packages(app, uid));
        for (int display : shownOn(app, uid)) screen(display);
    }

    private static List<String> packages(App app, int uid) {
        String[] of = uid < 0 ? null : app.getPackageManager().getPackagesForUid(uid);
        return of == null ? Collections.emptyList() : Arrays.asList(of);
    }

    /** The displays where an app shows; every display when that is not known. */
    static Set<Integer> shownOn(App app, int uid) {
        return AgentPolicy.typedOn(shown(app), packages(app, uid), uid / 100000);
    }

    static List<AgentPolicy.Front> shown(App app) {
        List<AgentPolicy.Front> shown = new ArrayList<>();
        for (ActivityManager.RunningTaskInfo t : app.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            if (!t.isVisible()) continue;
            for (ComponentName c : new ComponentName[] {t.topActivity, t.baseActivity}) {
                if (c != null) shown.add(new AgentPolicy.Front(Browser.display(t), Browser.user(t), c.getPackageName()));
            }
        }
        return shown;
    }

    /** The app whose keyboard was checked for this call, null when nothing is kept from agents. */
    static Integer typingInto() {
        return typing.get();
    }

    private static Collection<String> webApps(App app, String page) throws Server.Failure {
        Collection<String> apps = appsOf(app, page);
        if (apps == null) throw new Server.Failure("not_found", "no app shows page " + page);
        return apps;
    }

    private static Collection<String> appsOf(App app, String page) {
        int pid = AgentPolicy.processOf(page);
        if (pid < 0) return Collections.singleton(Browser.CHROMIUM);
        List<ActivityManager.RunningAppProcessInfo> all = app.getSystemService(ActivityManager.class).getRunningAppProcesses();
        if (all != null) for (ActivityManager.RunningAppProcessInfo i : all) if (i.pid == pid && i.pkgList != null) return Arrays.asList(i.pkgList);
        return null;
    }

    private static JSONObject filter(App app, String method, JSONObject r) throws Exception {
        switch (method) {
            case "web.pages":
                return keep(r, "pages", o -> {
                    Collection<String> apps = appsOf(app, o.optString("page"));
                    return apps != null && AgentPolicy.refused(Reach.unread(), apps) == null;
                });
            case "notifications.list":
                return keep(r, "notifications", o -> !Reach.unread().contains(o.optString("package")));
            case "files.recent":
                return keep(r, "files", o -> {
                    if (Reach.unread().contains(o.optString("package"))) return false;
                    for (String pkg : Reach.unread()) if (AgentPolicy.inFolder(method, o.optString("path"), pkg)) return false;
                    return true;
                });
            case "ime.state":
                JSONObject editor = r.optJSONObject("editor");
                if (editor != null) app(editor.optString("package"));
                return r;
            case "logs.read":
                Set<Integer> uids = new HashSet<>();
                for (String pkg : Reach.unread()) {
                    for (int user : Profiles.userIds(app)) {
                        try {
                            uids.add(Apps.packageUid(app, pkg, user) % 100000);
                        } catch (android.content.pm.PackageManager.NameNotFoundException ignored) {
                        }
                    }
                }
                return keep(r, "entries", o -> !uids.contains(o.optInt("uid", -1) % 100000));
            default:
                return r;
        }
    }

    private interface Keep {
        boolean test(JSONObject o) throws Exception;
    }

    private static JSONObject keep(JSONObject r, String key, Keep keep) throws Exception {
        JSONArray all = r.optJSONArray(key);
        if (all == null) return r;
        JSONArray out = new JSONArray();
        for (int i = 0; i < all.length(); i++) if (keep.test(all.getJSONObject(i))) out.put(all.get(i));
        return r.put(key, out);
    }

    static void app(String pkg) throws Server.Failure {
        if (pkg != null) apps(Collections.singleton(pkg));
    }

    private static void apps(Collection<String> packages) throws Server.Failure {
        String pkg = guarded() ? AgentPolicy.refused(Reach.unread(), packages) : null;
        if (pkg != null) throw refusal(pkg);
    }

    static boolean kept(String pkg) {
        return guarded() && Reach.unread().contains(pkg);
    }

    private static Server.Failure refusal(String pkg) {
        return new Server.Failure("excluded", "the owner keeps " + pkg + " from being read");
    }

    /** Refuses while an app the owner keeps from being read shows on a display (any, when negative). */
    static void screen(int display) throws Exception {
        if (!guarded() || Reach.unread().isEmpty()) return;
        for (ActivityManager.RunningTaskInfo t : App.instance.getSystemService(ActivityManager.class).getRunningTasks(100)) {
            if (!t.isVisible() || (display >= 0 ? Browser.display(t) != display : Displays.hidden(Browser.display(t)))) continue;
            List<String> shown = new ArrayList<>();
            for (ComponentName c : new ComponentName[] {t.topActivity, t.baseActivity}) if (c != null) shown.add(c.getPackageName());
            apps(shown);
        }
        if (Reach.off()) processes();
        else Ui.checkWindows(display);
    }

    /** Asked before Popcan itself looks for a field on a display, whoever the call is for. */
    static void readable(int display) throws Exception {
        if (Reach.off()) throw Reach.offFailure();
        Boolean was = reading.get();
        reading.set(true);
        try {
            screen(display);
        } finally {
            if (was == null) reading.remove();
        }
    }

    /** Without the reader nobody can tell on which display an app's window is, so an app that may show one counts. */
    private static void processes() throws Server.Failure {
        List<ActivityManager.RunningAppProcessInfo> all = App.instance.getSystemService(ActivityManager.class).getRunningAppProcesses();
        if (all == null) throw new Server.Failure("not_ready", "which apps show something is not known");
        for (ActivityManager.RunningAppProcessInfo i : all) {
            if (i.importance <= ActivityManager.RunningAppProcessInfo.IMPORTANCE_VISIBLE && i.pkgList != null) apps(Arrays.asList(i.pkgList));
        }
    }

    static void element(AccessibilityNodeInfo n) throws Server.Failure {
        if (guarded() && n.getPackageName() != null) app(n.getPackageName().toString());
    }

    interface Job {
        void run() throws Exception;
    }

    /** The job with the caller's standing, for another thread. */
    static Job carry(Job job) {
        if (!asking()) return job;
        return () -> {
            asking.set(true);
            try {
                job.run();
            } finally {
                asking.remove();
            }
        };
    }
}
