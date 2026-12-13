package app.popcan.device;

import android.app.AppOpsManager;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.PowerManager;
import android.os.Process;
import android.os.UserHandle;
import android.util.Log;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.lang.reflect.Method;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashMap;
import java.util.HashSet;
import java.util.Iterator;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;
import java.util.concurrent.atomic.AtomicBoolean;
import org.json.JSONArray;
import org.json.JSONObject;

final class PermissionPolicy {
    static final String OP_EXACT_ALARM = "android:schedule_exact_alarm";
    static final String OP_HIBERNATION = "android:auto_revoke_permissions_if_unused";
    static final String OP_FULL_SCREEN = "android:use_full_screen_intent";
    static final String EXACT_ALARM = "android.permission.SCHEDULE_EXACT_ALARM";
    static final String FULL_SCREEN = "android.permission.USE_FULL_SCREEN_INTENT";
    private static final String BATTERY = "android.permission.REQUEST_IGNORE_BATTERY_OPTIMIZATIONS";
    private static final String NOTIFICATIONS = "android.permission.POST_NOTIFICATIONS";
    private static final String FULL_SCREEN_OFF = "fullScreenOff";
    private static final Set<String> LEVELS = Set.of(Levels.ALLOW, Levels.USE, Levels.ASK, Levels.DENY);
    private static final Set<String> BATTERY_MODES = Set.of("unrestricted", "optimized", "restricted");
    private static final int MAX_APPS = 2000;

    private static Context ctx;
    private static Handler work;
    private static final AtomicBoolean queued = new AtomicBoolean();
    private static volatile JSONObject lastPass;

    private PermissionPolicy() {}

    static void features(JSONArray f) {
        f.put("permissionPolicy");
    }

    static void start(Context c) {
        ctx = c.getApplicationContext();
        HandlerThread t = new HandlerThread("popcan-permissions");
        t.start();
        work = new Handler(t.getLooper());
        work.post(PermissionPolicy::baseline);
        queueAll();
        IntentFilter f = new IntentFilter(Intent.ACTION_PACKAGE_ADDED);
        f.addAction(Intent.ACTION_PACKAGE_FULLY_REMOVED);
        f.addDataScheme("package");
        ctx.registerReceiver(new BroadcastReceiver() {
            @Override
            public void onReceive(Context c, Intent i) {
                if (i.getData() == null) return;
                String pkg = i.getData().getSchemeSpecificPart();
                if (Intent.ACTION_PACKAGE_FULLY_REMOVED.equals(i.getAction())) removed(pkg);
                else reconcile(pkg);
            }
        }, f, null, work, Context.RECEIVER_NOT_EXPORTED);
    }

    private static void queueAll() {
        if (!queued.compareAndSet(false, true)) return;
        work.post(() -> {
            queued.set(false);
            reconcileAll();
        });
    }

    static JSONObject get(JSONObject p) throws Exception {
        JSONObject out;
        synchronized (PermissionPolicy.class) {
            out = json(load());
        }
        JSONObject pass = lastPass;
        if (pass != null) out.put("lastPass", pass);
        return out;
    }

    static JSONObject set(JSONObject p) throws Exception {
        Grants.Policy next = parse(p, false);
        JSONObject out;
        synchronized (PermissionPolicy.class) {
            Grants.Policy old = load();
            if (p.isNull("apps")) next.choices = old.choices;
            if (p.isNull("access")) next.access = old.access;
            save(next);
            for (Map.Entry<String, Map<String, String>> e : old.choices.entrySet()) {
                Map<String, String> now = next.choices(e.getKey());
                for (String group : e.getValue().keySet()) if (!now.containsKey(group)) clearUser(e.getKey(), group);
            }
            out = json(next);
        }
        queueAll();
        return out;
    }

    private static final Map<String, Boolean> heldBefore = new HashMap<>();

    static synchronized List<String> atInstall(PackageInfo archive, boolean grant) {
        List<String> out = new ArrayList<>();
        if (archive == null) return out;
        String pkg = archive.packageName;
        try {
            JSONObject st = state();
            heldBefore.put(pkg, held(st, pkg));
            hold(st, pkg, !grant);
            saveState(st);
        } catch (Exception e) {
            Log.w(App.TAG, "permissions: " + e);
        }
        if (!grant) return out;
        Grants.Policy pol = load().forInstall();
        PackageManager pm = ctx.getPackageManager();
        PackageInfo now = installed(pkg);
        Set<String> had = new HashSet<>(now == null || now.requestedPermissions == null ? List.of() : Arrays.asList(now.requestedPermissions));
        List<Grants.Perm> perms = new ArrayList<>();
        for (String name : Packages.runtime(archive)) perms.add(had.contains(name) ? perm(pm, pkg, name) : fresh(name));
        out.addAll(Grants.plan(pol, false, Set.of(), pol.choices(pkg), perms).grant);
        return out;
    }

    static synchronized void installFailed(String pkg) {
        Boolean was = heldBefore.remove(pkg);
        if (was == null) return;
        try {
            JSONObject st = state();
            if (installed(pkg) == null) st.getJSONObject("apps").remove(pkg);
            else hold(st, pkg, was);
            saveState(st);
        } catch (Exception e) {
            Log.w(App.TAG, "permissions: " + e);
        }
    }

    static void installed(String pkg, List<String> granted) {
        synchronized (PermissionPolicy.class) {
            heldBefore.remove(pkg);
            try {
                JSONObject st = state();
                PackageManager pm = ctx.getPackageManager();
                JSONArray ours = ours(st, pkg);
                for (String perm : granted) {
                    if (pm.checkPermission(perm, pkg) == PackageManager.PERMISSION_GRANTED && !contains(ours, perm)) ours.put(perm);
                }
                saveState(st);
            } catch (Exception e) {
                Log.w(App.TAG, "permissions: " + e);
            }
        }
        reconcile(pkg);
    }

    static synchronized void hold(String pkg, boolean held) {
        try {
            JSONObject st = state();
            hold(st, pkg, held);
            saveState(st);
        } catch (Exception e) {
            Log.w(App.TAG, "permissions: " + e);
        }
    }

    static synchronized void choose(String pkg, String group, String level) throws IOException {
        Grants.Policy pol = load();
        pol.choices.computeIfAbsent(pkg, k -> new TreeMap<>()).put(group, level);
        save(pol);
        try {
            JSONObject st = state();
            JSONArray ours = ours(st, pkg), keep = new JSONArray();
            for (int i = 0; i < ours.length(); i++) if (!group.equals(Grants.group(ours.optString(i)))) keep.put(ours.optString(i));
            st.getJSONObject("apps").getJSONObject(pkg).put("granted", keep);
            saveState(st);
        } catch (Exception e) {
            Log.w(App.TAG, "permissions: " + e);
        }
    }

    static void forget(String pkg, String group) throws IOException {
        synchronized (PermissionPolicy.class) {
            Grants.Policy pol = load();
            Map<String, String> m = pol.choices.get(pkg);
            if (m != null && m.remove(group) != null) {
                if (m.isEmpty()) pol.choices.remove(pkg);
                save(pol);
            }
            clearUser(pkg, group);
        }
        reconcile(pkg);
    }

    static synchronized void chooseAccess(String pkg, Map<String, String> chosen) throws IOException {
        Grants.Policy pol = load();
        pol.access.computeIfAbsent(pkg, k -> new TreeMap<>()).putAll(chosen);
        save(pol);
    }

    static synchronized boolean refused(String pkg, String group, List<String> perms) {
        try {
            JSONObject a = state().getJSONObject("apps").optJSONObject(pkg);
            if (a == null) return false;
            JSONArray r = a.optJSONArray("rejected"), rc = a.optJSONArray("rejectedChoices");
            if (r != null) for (String perm : perms) if (contains(r, perm)) return true;
            if (rc != null) for (int i = 0; i < rc.length(); i++) if (rc.optString(i).startsWith(group + "=")) return true;
        } catch (Exception e) {
            Log.w(App.TAG, "permissions: " + e);
        }
        return false;
    }

    static synchronized String origin(String pkg, String group, List<String> perms, boolean granted) {
        if (load().choices(pkg).containsKey(group)) return "owner";
        if (!granted) return null;
        try {
            JSONArray ours = ours(state(), pkg);
            for (String perm : perms) if (contains(ours, perm)) return "popcan";
        } catch (Exception e) {
            Log.w(App.TAG, "permissions: " + e);
        }
        return "app";
    }

    private static synchronized void baseline() {
        try {
            JSONObject st = state();
            if (st.optBoolean("baseline")) return;
            Grants.Policy all = new Grants.Policy(), pol = load();
            PackageManager pm = ctx.getPackageManager();
            JSONObject apps = st.getJSONObject("apps");
            for (PackageInfo pi : pm.getInstalledPackages(PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS))) {
                if (!eligible(pi) || apps.has(pi.packageName)) continue;
                List<Grants.Perm> perms = new ArrayList<>();
                for (String name : Packages.runtime(pi)) perms.add(perm(pm, pi.packageName, name));
                if (!Grants.plan(all, false, Set.of(), pol.choices(pi.packageName), perms).grant.isEmpty()) hold(st, pi.packageName, true);
            }
            st.put("baseline", true);
            saveState(st);
        } catch (Exception e) {
            Log.w(App.TAG, "permissions: baseline: " + e);
        }
    }

    static void reconcileAll() {
        String version;
        synchronized (PermissionPolicy.class) {
            version = load().version;
        }
        JSONArray changed = new JSONArray();
        try {
            for (PackageInfo pi : ctx.getPackageManager().getInstalledPackages(PackageManager.PackageInfoFlags.of(0))) {
                if (reconcile(pi.packageName)) changed.put(pi.packageName);
            }
        } catch (RuntimeException e) {
            Log.w(App.TAG, "permissions: " + e);
        }
        try {
            lastPass = new JSONObject().put("version", version).put("at", System.currentTimeMillis()).put("changed", changed);
        } catch (org.json.JSONException e) {
            Log.w(App.TAG, "permissions: " + e);
        }
    }

    static synchronized boolean reconcile(String pkg) {
        try {
            PackageInfo pi = installed(pkg);
            if (pi == null || !eligible(pi)) return false;
            return run(pkg, pi);
        } catch (Exception e) {
            Log.w(App.TAG, "permissions " + pkg + ": " + e);
            return false;
        }
    }

    static synchronized void reconcileUser(String pkg, int userId) {
        if (userId <= 0) {
            reconcile(pkg);
            return;
        }
        try {
            UserHandle uh = (UserHandle) UserHandle.class.getMethod("of", int.class).invoke(null, userId);
            Context uc = (Context) Context.class.getMethod("createPackageContextAsUser", String.class, int.class, UserHandle.class)
                    .invoke(ctx, ctx.getPackageName(), 0, uh);
            PackageManager upm = uc.getPackageManager();
            PackageInfo pi = upm.getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS));
            if (pi == null || !eligible(pi)) return;
            Grants.Policy pol = load();
            boolean held = held(state(), pkg);
            List<Grants.Perm> perms = new ArrayList<>();
            for (String name : Packages.runtime(pi)) perms.add(perm(upm, pkg, name));
            Grants.Plan plan = Grants.plan(pol, held, Set.of(), pol.choices(pkg), perms);
            Method grant = PackageManager.class.getMethod("grantRuntimePermission", String.class, String.class, UserHandle.class);
            for (String perm : plan.grant) {
                try {
                    upm.addWhitelistedRestrictedPermission(pkg, perm, PackageManager.FLAG_PERMISSION_WHITELIST_INSTALLER);
                } catch (RuntimeException ignored) {
                }
                try {
                    grant.invoke(upm, pkg, perm, uh);
                } catch (ReflectiveOperationException | RuntimeException ignored) {
                }
            }
            int uid = pi.applicationInfo.uid;
            AppOpsManager ops = ctx.getSystemService(AppOpsManager.class);
            Set<String> asked = new HashSet<>(pi.requestedPermissions == null ? List.of() : Arrays.asList(pi.requestedPermissions));
            if (Grants.exactAlarm(pol, held, asked.contains(EXACT_ALARM), ops.unsafeCheckOpRawNoThrow(OP_EXACT_ALARM, uid, pkg) == AppOpsManager.MODE_DEFAULT)) {
                setOp(OP_EXACT_ALARM, uid, pkg, AppOpsManager.MODE_ALLOWED);
            }
            if (Grants.noHibernation(pol, held, ops.unsafeCheckOpRawNoThrow(OP_HIBERNATION, uid, pkg) == AppOpsManager.MODE_DEFAULT)) {
                setOp(OP_HIBERNATION, uid, pkg, AppOpsManager.MODE_IGNORED);
            }
        } catch (Exception e) {
            Log.w(App.TAG, "permissions user " + userId + " " + pkg + ": " + e);
        }
    }

    private static boolean run(String pkg, PackageInfo pi) throws Exception {
        Grants.Policy pol = load();
        JSONObject st = state();
        boolean held = held(st, pkg);
        PackageManager pm = ctx.getPackageManager();
        Map<String, String> choices = pol.choices(pkg), access = pol.access(pkg);
        JSONArray applied = new JSONArray(), granted = new JSONArray(), skipped = new JSONArray(), specials = new JSONArray();
        boolean rejected = false;
        JSONObject app = app(st, pkg);
        if (app.optLong("versionCode", -1) != pi.getLongVersionCode()) {
            app.put("versionCode", pi.getLongVersionCode()).put("rejected", new JSONArray()).put("rejectedChoices", new JSONArray());
        }
        JSONArray refused = app.optJSONArray("rejected");
        if (refused == null) app.put("rejected", refused = new JSONArray());
        JSONArray refusedChoices = app.optJSONArray("rejectedChoices");
        if (refusedChoices == null) app.put("rejectedChoices", refusedChoices = new JSONArray());
        for (Map.Entry<String, String> c : choices.entrySet()) {
            String key = c.getKey() + "=" + c.getValue();
            if (contains(refusedChoices, key)) continue;
            try {
                String now = AppSettings.currentLevel(ctx, pkg, c.getKey());
                if (now == null || now.equals(c.getValue())) continue;
                AppSettings.apply(ctx, pkg, c.getKey(), c.getValue());
                applied.put(new JSONObject().put("group", c.getKey()).put("level", c.getValue()));
            } catch (Exception f) {
                skipped.put(new JSONObject().put("permission", c.getKey()).put("reason", "rejected"));
                refusedChoices.put(key);
                rejected = true;
            }
        }
        for (Map.Entry<String, String> c : access.entrySet()) {
            String key = c.getKey() + "=" + c.getValue();
            if (contains(refusedChoices, key)) continue;
            try {
                if (!AppSettings.accessRequested(ctx, pkg, c.getKey()) || AppSettings.accessIs(ctx, pkg, c.getKey(), c.getValue())) continue;
                AppSettings.applyAccess(ctx, pkg, c.getKey(), c.getValue());
                if (!AppSettings.accessIs(ctx, pkg, c.getKey(), c.getValue())) throw new Server.Failure("rejected", c.getKey() + " stays");
                applied.put(new JSONObject().put("group", c.getKey()).put("level", c.getValue()));
            } catch (Exception f) {
                skipped.put(new JSONObject().put("permission", c.getKey()).put("reason", "rejected"));
                refusedChoices.put(key);
                rejected = true;
            }
        }
        List<Grants.Perm> perms = new ArrayList<>();
        for (String name : Packages.runtime(pi)) perms.add(perm(pm, pkg, name));
        JSONArray ours = ours(st, pkg);
        Set<String> mine = new HashSet<>();
        for (int i = 0; i < ours.length(); i++) mine.add(ours.optString(i));
        Grants.Plan plan = Grants.plan(pol, held, mine, choices, perms);
        JSONArray refusedNow = refused;
        plan.grant.removeIf(perm -> contains(refusedNow, perm));
        Method grant = PackageManager.class.getMethod("grantRuntimePermission", String.class, String.class, UserHandle.class);
        UserHandle user = Process.myUserHandle();
        for (String perm : plan.grant) {
            try {
                pm.addWhitelistedRestrictedPermission(pkg, perm, PackageManager.FLAG_PERMISSION_WHITELIST_INSTALLER);
            } catch (RuntimeException ignored) {
            }
            try {
                grant.invoke(pm, pkg, perm, user);
            } catch (ReflectiveOperationException | RuntimeException ignored) {
            }
            if (pm.checkPermission(perm, pkg) == PackageManager.PERMISSION_GRANTED) {
                granted.put(perm);
                if (!mine.contains(perm)) ours.put(perm);
                clearFlags(pkg, perm, flag("FLAG_PERMISSION_REVIEW_REQUIRED") | flag("FLAG_PERMISSION_ONE_TIME"));
            } else {
                skipped.put(new JSONObject().put("permission", perm).put("reason", "rejected"));
                refused.put(perm);
                rejected = true;
            }
        }
        for (String perm : plan.clear) clearFlags(pkg, perm, flag("FLAG_PERMISSION_REVIEW_REQUIRED") | flag("FLAG_PERMISSION_ONE_TIME"));
        for (String[] s : plan.skipped) skipped.put(new JSONObject().put("permission", s[0]).put("reason", s[1]));
        Set<String> asked = new HashSet<>(pi.requestedPermissions == null ? List.of() : Arrays.asList(pi.requestedPermissions));
        int uid = pi.applicationInfo.uid;
        AppOpsManager ops = ctx.getSystemService(AppOpsManager.class);
        JSONArray done = special(st, pkg);
        if (!access.containsKey("exactAlarm")
                && Grants.exactAlarm(pol, held, asked.contains(EXACT_ALARM), ops.unsafeCheckOpRawNoThrow(OP_EXACT_ALARM, uid, pkg) == AppOpsManager.MODE_DEFAULT)) {
            if (setOp(OP_EXACT_ALARM, uid, pkg, AppOpsManager.MODE_ALLOWED)) specials.put(Grants.EXACT_ALARM);
        }
        if (!access.containsKey("hibernation") && Grants.noHibernation(pol, held, ops.unsafeCheckOpRawNoThrow(OP_HIBERNATION, uid, pkg) == AppOpsManager.MODE_DEFAULT)) {
            if (setOp(OP_HIBERNATION, uid, pkg, AppOpsManager.MODE_IGNORED)) specials.put(Grants.NO_HIBERNATION);
        }
        if (!held && pol.on && asked.contains(FULL_SCREEN) && !access.containsKey("fullScreen") && !contains(done, FULL_SCREEN_OFF)) {
            if (ops.unsafeCheckOpRawNoThrow(OP_FULL_SCREEN, uid, pkg) == AppOpsManager.MODE_DEFAULT) setOp(OP_FULL_SCREEN, uid, pkg, AppOpsManager.MODE_ERRORED);
            done.put(FULL_SCREEN_OFF);
        }
        boolean exempt = ctx.getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(pkg);
        boolean notifies = pm.checkPermission(NOTIFICATIONS, pkg) == PackageManager.PERMISSION_GRANTED;
        if (Grants.battery(pol, held, asked.contains(BATTERY), notifies, exempt, access.containsKey("battery") || contains(done, Grants.BATTERY))) {
            try {
                Class<?> pem = Class.forName("android.os.PowerExemptionManager");
                pem.getMethod("addToPermanentAllowList", String.class).invoke(ctx.getSystemService(pem), pkg);
                specials.put(Grants.BATTERY);
            } catch (ReflectiveOperationException | RuntimeException e) {
                skipped.put(new JSONObject().put("permission", Grants.BATTERY).put("reason", "rejected"));
                rejected = true;
            }
            done.put(Grants.BATTERY);
        }
        saveState(st);
        if (applied.length() == 0 && granted.length() == 0 && specials.length() == 0 && !rejected) return false;
        Server.emit("permissions.reconciled", new JSONObject().put("package", pkg).put("granted", granted).put("special", specials)
                .put("applied", applied).put("skipped", skipped));
        return true;
    }

    private static boolean eligible(PackageInfo pi) {
        if (pi.packageName.equals(ctx.getPackageName()) || pi.applicationInfo == null) return false;
        if (pi.applicationInfo.uid < Process.FIRST_APPLICATION_UID) return false;
        return (pi.applicationInfo.flags & ApplicationInfo.FLAG_SYSTEM) == 0 || SystemPackages.user(pi.packageName);
    }

    private static synchronized void removed(String pkg) {
        try {
            JSONObject st = state();
            boolean keep = held(st, pkg) && (heldBefore.containsKey(pkg) || installed(pkg) != null);
            st.getJSONObject("apps").remove(pkg);
            if (keep) hold(st, pkg, true);
            saveState(st);
        } catch (Exception e) {
            Log.w(App.TAG, "permissions: " + e);
        }
    }

    private static void clearUser(String pkg, String group) {
        PackageInfo pi = installed(pkg);
        if (pi == null || pi.requestedPermissions == null) return;
        try {
            int mask = flag("FLAG_PERMISSION_USER_SET") | flag("FLAG_PERMISSION_USER_FIXED") | flag("FLAG_PERMISSION_ONE_TIME");
            for (String perm : pi.requestedPermissions) if (group.equals(Grants.group(perm))) clearFlags(pkg, perm, mask);
        } catch (ReflectiveOperationException e) {
            Log.w(App.TAG, "permissions: " + e);
        }
    }

    private static void clearFlags(String pkg, String perm, int mask) {
        try {
            PackageManager.class.getMethod("updatePermissionFlags", String.class, String.class, int.class, int.class, UserHandle.class)
                    .invoke(ctx.getPackageManager(), perm, pkg, mask, 0, Process.myUserHandle());
        } catch (ReflectiveOperationException | RuntimeException e) {
            Log.d(App.TAG, "permissions: flags " + perm + ": " + e);
        }
    }

    private static boolean setOp(String op, int uid, String pkg, int mode) {
        try {
            AppOpsManager.class.getMethod("setMode", String.class, int.class, String.class, int.class)
                    .invoke(ctx.getSystemService(AppOpsManager.class), op, uid, pkg, mode);
            return true;
        } catch (ReflectiveOperationException | RuntimeException e) {
            Log.w(App.TAG, "permissions: " + op + " " + pkg + ": " + e);
            return false;
        }
    }

    private static int flag(String name) throws ReflectiveOperationException {
        return PackageManager.class.getField(name).getInt(null);
    }

    private static Grants.Perm fresh(String name) {
        Grants.Perm p = new Grants.Perm(name);
        p.runtime = true;
        return p;
    }

    private static Grants.Perm perm(PackageManager pm, String pkg, String name) {
        Grants.Perm p = fresh(name);
        p.granted = pm.checkPermission(name, pkg) == PackageManager.PERMISSION_GRANTED;
        try {
            int f = (int) PackageManager.class.getMethod("getPermissionFlags", String.class, String.class, UserHandle.class)
                    .invoke(pm, name, pkg, Process.myUserHandle());
            p.userSet = (f & flag("FLAG_PERMISSION_USER_SET")) != 0;
            p.userFixed = (f & flag("FLAG_PERMISSION_USER_FIXED")) != 0;
            p.fixed = (f & (flag("FLAG_PERMISSION_POLICY_FIXED") | flag("FLAG_PERMISSION_SYSTEM_FIXED"))) != 0;
            p.review = (f & flag("FLAG_PERMISSION_REVIEW_REQUIRED")) != 0;
            p.oneTime = (f & flag("FLAG_PERMISSION_ONE_TIME")) != 0;
        } catch (ReflectiveOperationException | RuntimeException e) {
            p.fixed = true;
        }
        return p;
    }

    private static PackageInfo installed(String pkg) {
        try {
            return ctx.getPackageManager().getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS));
        } catch (PackageManager.NameNotFoundException e) {
            return null;
        }
    }

    static Grants.Policy parse(JSONObject p, boolean stored) throws Server.Failure {
        Grants.Policy pol = new Grants.Policy();
        Object v = p.opt("version");
        if (v != null && !(v instanceof String)) throw new Server.Failure("bad_params", "version must be a string");
        pol.version = v == null ? "" : (String) v;
        if (pol.version.length() > Limits.ID) throw new Server.Failure("bad_params", "version is too long");
        String mode = p.optString("mode", "all");
        if (stored && mode.equals("none")) {
            pol.configured = false;
        } else if (!mode.equals("all") && !mode.equals("off")) {
            throw new Server.Failure("bad_params", "mode must be all or off");
        }
        pol.on = mode.equals("all");
        if (!p.isNull("special")) {
            pol.special.clear();
            JSONArray a = Limits.list(p, "special");
            for (int i = 0; i < a.length(); i++) {
                String s = a.optString(i, "");
                if (!Grants.SPECIAL.contains(s)) throw new Server.Failure("bad_params", "special holds exactAlarm, noHibernation and battery only");
                pol.special.add(s);
            }
        }
        JSONArray ex = p.isNull("exclude") ? new JSONArray() : Limits.list(p, "exclude");
        for (int i = 0; i < ex.length(); i++) {
            String g = ex.optString(i, "");
            if (!Grants.known(g)) throw new Server.Failure("bad_params", "unknown group " + g);
            pol.exclude.add(g);
        }
        if (!p.isNull("apps")) {
            JSONObject apps = p.optJSONObject("apps");
            if (apps == null || apps.length() > MAX_APPS) throw new Server.Failure("bad_params", "apps must be an object of at most " + MAX_APPS + " packages");
            for (Iterator<String> it = apps.keys(); it.hasNext();) {
                String pkg = it.next();
                if (!Packages.PACKAGE.matcher(pkg).matches() || pkg.length() > Limits.ID) throw new Server.Failure("bad_params", "apps must be keyed by package names");
                JSONObject groups = apps.optJSONObject(pkg);
                if (groups == null) throw new Server.Failure("bad_params", "apps." + pkg + " must map groups to levels");
                Map<String, String> m = new TreeMap<>();
                for (Iterator<String> g = groups.keys(); g.hasNext();) {
                    String group = g.next();
                    String lv = groups.optString(group, "");
                    if (!Grants.known(group) || !LEVELS.contains(lv)) throw new Server.Failure("bad_params", "apps." + pkg + "." + group + " must be a known group with allow, use, ask or deny");
                    m.put(group, lv);
                }
                if (!m.isEmpty()) pol.choices.put(pkg, m);
            }
        }
        if (!p.isNull("access")) {
            JSONObject access = p.optJSONObject("access");
            if (access == null || access.length() > MAX_APPS) throw new Server.Failure("bad_params", "access must be an object of at most " + MAX_APPS + " packages");
            for (Iterator<String> it = access.keys(); it.hasNext();) {
                String pkg = it.next();
                if (!Packages.PACKAGE.matcher(pkg).matches() || pkg.length() > Limits.ID) throw new Server.Failure("bad_params", "access must be keyed by package names");
                JSONObject a = access.optJSONObject(pkg);
                if (a == null) throw new Server.Failure("bad_params", "access." + pkg + " must be an object");
                Map<String, String> m = new TreeMap<>();
                for (Iterator<String> k = a.keys(); k.hasNext();) {
                    String name = k.next();
                    Object val = a.opt(name);
                    if (name.equals("battery") && BATTERY_MODES.contains(val)) m.put(name, (String) val);
                    else if (Grants.ACCESS.contains(name) && !name.equals("battery") && val instanceof Boolean) m.put(name, val.toString());
                    else throw new Server.Failure("bad_params", "access." + pkg + "." + name + " is not exactAlarm, hibernation, fullScreen or allFiles (true or false) or battery");
                }
                if (!m.isEmpty()) pol.access.put(pkg, m);
            }
        }
        return pol;
    }

    static JSONObject json(Grants.Policy pol) throws Exception {
        JSONObject apps = new JSONObject();
        for (Map.Entry<String, Map<String, String>> e : pol.choices.entrySet()) apps.put(e.getKey(), new JSONObject(e.getValue()));
        JSONObject access = new JSONObject();
        for (Map.Entry<String, Map<String, String>> e : pol.access.entrySet()) {
            JSONObject a = new JSONObject();
            for (Map.Entry<String, String> v : e.getValue().entrySet()) {
                a.put(v.getKey(), v.getKey().equals("battery") ? v.getValue() : (Object) Boolean.valueOf(v.getValue()));
            }
            access.put(e.getKey(), a);
        }
        String mode = !pol.configured ? "none" : pol.on ? "all" : "off";
        return new JSONObject().put("version", pol.version).put("mode", mode).put("special", new JSONArray(pol.special))
                .put("exclude", new JSONArray(pol.exclude)).put("apps", apps).put("access", access);
    }

    private static File dir() {
        return new File(ctx.getFilesDir(), "permissions");
    }

    private static Grants.Policy load() {
        File f = new File(dir(), "policy.json");
        if (!f.exists()) return Grants.Policy.unconfigured();
        try {
            return parse(new JSONObject(new String(Files.readAllBytes(f.toPath()), StandardCharsets.UTF_8)), true);
        } catch (Exception e) {
            Log.w(App.TAG, "permissions: policy: " + e);
            return Grants.Policy.unconfigured();
        }
    }

    private static void save(Grants.Policy pol) throws IOException {
        try {
            atomic(new File(dir(), "policy.json"), json(pol).toString());
        } catch (IOException e) {
            throw e;
        } catch (Exception e) {
            throw new IOException(e);
        }
    }

    private static JSONObject state() throws Exception {
        File f = new File(dir(), "state.json");
        JSONObject st = f.exists() ? new JSONObject(new String(Files.readAllBytes(f.toPath()), StandardCharsets.UTF_8)) : new JSONObject();
        if (st.optJSONObject("apps") == null) st.put("apps", new JSONObject());
        return st;
    }

    private static void saveState(JSONObject st) throws IOException {
        atomic(new File(dir(), "state.json"), st.toString());
    }

    private static JSONObject app(JSONObject st, String pkg) throws Exception {
        JSONObject apps = st.getJSONObject("apps");
        JSONObject a = apps.optJSONObject(pkg);
        if (a == null) {
            a = new JSONObject();
            apps.put(pkg, a);
        }
        for (String k : new String[] {"granted", "special"}) if (a.optJSONArray(k) == null) a.put(k, new JSONArray());
        return a;
    }

    private static JSONArray ours(JSONObject st, String pkg) throws Exception {
        return app(st, pkg).getJSONArray("granted");
    }

    private static JSONArray special(JSONObject st, String pkg) throws Exception {
        return app(st, pkg).getJSONArray("special");
    }

    private static boolean held(JSONObject st, String pkg) {
        JSONObject a = st.optJSONObject("apps").optJSONObject(pkg);
        return a != null && a.optBoolean("held");
    }

    private static void hold(JSONObject st, String pkg, boolean held) throws Exception {
        JSONObject a = app(st, pkg);
        if (held) a.put("held", true);
        else a.remove("held");
    }

    private static boolean contains(JSONArray a, String s) {
        for (int i = 0; i < a.length(); i++) if (s.equals(a.optString(i))) return true;
        return false;
    }

    private static void atomic(File f, String text) throws IOException {
        File d = f.getParentFile();
        if (!d.isDirectory() && !d.mkdirs()) throw new IOException("no permissions directory");
        File tmp = new File(d, "." + f.getName() + ".tmp");
        try (FileOutputStream out = new FileOutputStream(tmp)) {
            out.write(text.getBytes(StandardCharsets.UTF_8));
            out.getFD().sync();
        }
        if (!tmp.renameTo(f)) throw new IOException("can't replace " + f.getName());
    }
}
