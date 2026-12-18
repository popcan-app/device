package app.popcan.device;

import android.app.AppOpsManager;
import android.app.usage.StorageStats;
import android.app.usage.StorageStatsManager;
import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.pm.verify.domain.DomainVerificationManager;
import android.content.pm.verify.domain.DomainVerificationUserState;
import android.os.Environment;
import android.os.PowerManager;
import android.os.Process;
import android.os.StatFs;
import android.os.SystemClock;
import android.os.UserHandle;
import android.os.storage.StorageManager;
import android.webkit.WebView;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collection;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;
import java.util.UUID;
import org.json.JSONArray;
import org.json.JSONObject;

final class AppSettings {
    static final String BACKGROUND_LOCATION = Grants.BACKGROUND_LOCATION;
    static final String[][] GROUPS = Grants.GROUPS;
    private static final Set<String> LEVELS = Set.of(Levels.ALLOW, Levels.USE, Levels.ASK, Levels.DENY);
    private static final String DEFAULT = "default";
    static final Set<String> CORE = Set.of("android", "com.android.systemui", "com.android.shell", "com.android.permissioncontroller",
            "com.android.webview", "com.android.networkstack", "com.android.networkstack.tethering", "com.android.packageinstaller",
            "com.android.inputdevices", "com.android.externalstorage", "com.android.server.telecom", "com.android.location.fused",
            Browser.CHROMIUM);
    private static final String OP_RUN_ANY = "android:run_any_in_background";
    private static final String OP_OVERLAY = "android:system_alert_window";
    private static final String OP_INSTALL = "android:request_install_packages";
    private static final String OP_ALL_FILES = "android:manage_external_storage";
    private static final String OVERLAY = "android.permission.SYSTEM_ALERT_WINDOW";
    private static final String ALL_FILES = "android.permission.MANAGE_EXTERNAL_STORAGE";
    private static final String USE_EXACT_ALARM = "android.permission.USE_EXACT_ALARM";
    private static final String INSTALL = "android.permission.REQUEST_INSTALL_PACKAGES";
    private static final int MAX_SIZES = 1000;
    private static final long BG_DATA_SETTLE_MS = 8000;
    private static final long BG_DATA_STABLE_MS = 1500;

    private AppSettings() {}

    static void features(JSONArray f) {
        f.put("appPermissions").put("appEnabled").put("appSizes").put("appAccess").put("packageExport").put("packageSigners")
                .put("imeSuppress").put("deviceStorage").put("appColors").put("linkSelection").put("appUsers").put("appFrozen");
        PermissionPolicy.features(f);
    }

    static Server.Handler handler(App app, String method) {
        switch (method) {
            case "apps.permissions":
                return p -> permissions(app, p);
            case "apps.permissions.set":
                return p -> setPermission(app, p);
            case "apps.enabled.set":
                return p -> setEnabled(app, p);
            case "apps.sizes":
                return p -> sizes(app, p);
            case "apps.access":
                return p -> access(app, p);
            case "apps.access.set":
                return p -> setAccess(app, p);
            case "packages.export":
                return p -> Export.describe(app, p);
            case "ime.suppress":
                return Ime::suppress;
            case "device.storage":
                return p -> storage();
            case "permissions.policy.get":
                return PermissionPolicy::get;
            case "permissions.policy.set":
                return PermissionPolicy::set;
            default:
                return null;
        }
    }

    private static String target(Context c, JSONObject p) throws Server.Failure {
        String pkg = Apps.installed(c, p);
        if (pkg.equals(c.getPackageName())) throw new Server.Failure("rejected", "the system app can't do that to itself");
        return pkg;
    }

    private static Object hidden(String name) throws ReflectiveOperationException {
        return PackageManager.class.getField(name).get(null);
    }

    private static int flag(String name) throws ReflectiveOperationException {
        return (int) hidden(name);
    }

    private static final class Group {
        final String name;
        final List<String> foreground = new ArrayList<>();
        String background;

        Group(String name) {
            this.name = name;
        }
    }

    private static List<String> asked(Context c, String pkg) throws Server.Failure {
        try {
            PackageInfo pi = c.getPackageManager().getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS));
            return pi.requestedPermissions == null ? List.of() : Arrays.asList(pi.requestedPermissions);
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed");
        }
    }

    private static List<Group> requested(Context c, String pkg, List<String> missing) throws Exception {
        PackageManager pm = c.getPackageManager();
        Set<String> asked = new HashSet<>(asked(c, pkg));
        List<Group> out = new ArrayList<>();
        for (String[] g : GROUPS) {
            Group group = new Group(g[0]);
            for (int i = 1; i < g.length; i++) {
                if (!asked.contains(g[i]) || !Packages.runtime(pm, g[i])) continue;
                if (g[i].equals(BACKGROUND_LOCATION)) group.background = g[i];
                else group.foreground.add(g[i]);
            }
            if (group.foreground.isEmpty()) missing.add(g[0]);
            else out.add(group);
        }
        return out;
    }

    private static int flagsOf(PackageManager pm, int user, String perm, String pkg) throws Exception {
        Method m = PackageManager.class.getMethod("getPermissionFlags", String.class, String.class, UserHandle.class);
        return (int) call(m, pm, perm, pkg, Profiles.of(user));
    }

    private static List<String> levels(Group g) {
        return Levels.choices(g.name, g.background != null);
    }

    private static JSONObject level(Context c, int user, String pkg, Group g) throws Exception {
        PackageManager pm = c.getPackageManager();
        int fixedMask = flag("FLAG_PERMISSION_POLICY_FIXED") | flag("FLAG_PERMISSION_SYSTEM_FIXED");
        int oneTimeFlag = flag("FLAG_PERMISSION_ONE_TIME");
        int userFixedFlag = flag("FLAG_PERMISSION_USER_FIXED");
        boolean granted = false, oneTime = false, userFixed = false, fixed = false;
        for (String perm : g.foreground) {
            int f = flagsOf(pm, user, perm, pkg);
            if (pm.checkPermission(perm, pkg) == PackageManager.PERMISSION_GRANTED) granted = true;
            oneTime |= (f & oneTimeFlag) != 0;
            userFixed |= (f & userFixedFlag) != 0;
            fixed |= (f & fixedMask) != 0;
        }
        boolean background = g.background != null && pm.checkPermission(g.background, pkg) == PackageManager.PERMISSION_GRANTED;
        if (g.background != null) fixed |= (flagsOf(pm, user, g.background, pkg) & fixedMask) != 0;
        String level = Levels.level(g.name, g.background != null, granted, background, oneTime, userFixed);
        JSONObject o = new JSONObject().put("group", g.name).put("level", level).put("levels", new JSONArray(levels(g)));
        if (fixed) o.put("fixed", true);
        List<String> all = new ArrayList<>(g.foreground);
        if (g.background != null) all.add(g.background);
        String origin = PermissionPolicy.origin(user, pkg, g.name, all, granted || background);
        if (origin != null) o.put("origin", origin);
        if (PermissionPolicy.refused(user, pkg, g.name, all)) o.put("refused", true);
        return o;
    }

    private static JSONObject named(JSONObject out, int user) throws Exception {
        return user == 0 ? out : out.put("user", user);
    }

    private static JSONObject permissions(Context app, JSONObject p) throws Exception {
        int user = Profiles.named(app, p);
        return permissions(Profiles.as(app, user), user, Apps.installed(app, p, user));
    }

    private static JSONObject permissions(Context c, int user, String pkg) throws Exception {
        List<String> missing = new ArrayList<>();
        JSONArray out = new JSONArray();
        for (Group g : requested(c, pkg, missing)) out.put(level(c, user, pkg, g));
        return named(new JSONObject().put("package", pkg).put("permissions", out).put("notRequested", new JSONArray(missing)), user);
    }

    private static JSONObject setPermission(Context app, JSONObject p) throws Exception {
        int user = Profiles.named(app, p);
        Context c = Profiles.as(app, user);
        String pkg = target(app, p);
        String name = Limits.id(p, "group");
        String lv = Limits.id(p, "level");
        if (!LEVELS.contains(lv) && !lv.equals(DEFAULT)) throw new Server.Failure("bad_params", "level must be allow, use, ask, deny or default");
        if (!Grants.known(name)) throw new Server.Failure("bad_params", "unknown group " + name);
        if (lv.equals(DEFAULT)) {
            if (group(c, pkg, name) == null) throw new Server.Failure("not_found", pkg + " doesn't request " + name);
            PermissionPolicy.forget(user, pkg, name);
            return permissions(c, user, pkg);
        }
        apply(c, user, pkg, name, lv);
        PermissionPolicy.choose(user, pkg, name, lv);
        return permissions(c, user, pkg);
    }

    private static Group group(Context c, String pkg, String name) throws Exception {
        for (Group x : requested(c, pkg, new ArrayList<>())) if (x.name.equals(name)) return x;
        return null;
    }

    static String currentLevel(Context c, int user, String pkg, String name) throws Exception {
        Group g = group(c, pkg, name);
        return g == null ? null : level(c, user, pkg, g).getString("level");
    }

    static void apply(Context c, int userId, String pkg, String name, String lv) throws Exception {
        Group g = group(c, pkg, name);
        if (g == null) throw new Server.Failure("not_found", pkg + " doesn't request " + name);
        if (!levels(g).contains(lv)) throw new Server.Failure("bad_params", name + " has no level " + lv + " for " + pkg);
        if (level(c, userId, pkg, g).optBoolean("fixed")) throw new Server.Failure("rejected", name + " is fixed by policy or the system");
        PackageManager pm = c.getPackageManager();
        UserHandle user = Profiles.of(userId);
        Method grant = PackageManager.class.getMethod("grantRuntimePermission", String.class, String.class, UserHandle.class);
        Method revoke = PackageManager.class.getMethod("revokeRuntimePermission", String.class, String.class, UserHandle.class);
        Method update = PackageManager.class.getMethod("updatePermissionFlags", String.class, String.class, int.class, int.class, UserHandle.class);
        int userSet = flag("FLAG_PERMISSION_USER_SET"), userFixed = flag("FLAG_PERMISSION_USER_FIXED"), oneTime = flag("FLAG_PERMISSION_ONE_TIME");
        int mask = userSet | userFixed | oneTime;
        boolean on = Levels.grants(lv);
        int values = userSet | (Levels.fixes(lv) ? userFixed : 0) | (Levels.oneTime(name, lv) ? oneTime : 0);
        List<String> all = new ArrayList<>(g.foreground);
        if (g.background != null) all.add(g.background);
        for (String perm : all) call(update, pm, perm, pkg, mask, values, user);
        if (on) {
            for (String perm : g.foreground) allow(pm, grant, pkg, perm, user);
        }
        if (g.background != null) {
            if (Levels.grantsBackground(lv)) allow(pm, grant, pkg, g.background, user);
            else if (pm.checkPermission(g.background, pkg) == PackageManager.PERMISSION_GRANTED) call(revoke, pm, pkg, g.background, user);
        }
        if (!on) {
            for (String perm : g.foreground) {
                if (pm.checkPermission(perm, pkg) == PackageManager.PERMISSION_GRANTED) call(revoke, pm, pkg, perm, user);
            }
        }
        String now = level(c, userId, pkg, g).getString("level");
        if (!now.equals(lv)) throw new Server.Failure("rejected", name + " of " + pkg + " stays " + now);
    }

    private static void allow(PackageManager pm, Method grant, String pkg, String perm, UserHandle user) {
        try {
            pm.addWhitelistedRestrictedPermission(pkg, perm, PackageManager.FLAG_PERMISSION_WHITELIST_INSTALLER);
        } catch (RuntimeException ignored) {
        }
        try {
            grant.invoke(pm, pkg, perm, user);
        } catch (ReflectiveOperationException | RuntimeException ignored) {
        }
    }

    private static JSONObject setEnabled(Context app, JSONObject p) throws Exception {
        int user = Profiles.named(app, p);
        Context c = Profiles.as(app, user);
        String pkg = target(app, p);
        Object v = p.opt("enabled");
        if (!(v instanceof Boolean)) throw new Server.Failure("bad_params", "enabled must be true or false");
        boolean on = (Boolean) v;
        if (Services.managed(pkg)) throw new Server.Failure("rejected", pkg + " is switched by services.configure");
        PackageManager pm = c.getPackageManager();
        if (!on) {
            String why = core(c, pkg);
            if (why != null) throw new Server.Failure("rejected", pkg + " can't be disabled: " + why);
        }
        pm.setApplicationEnabledSetting(pkg, on ? PackageManager.COMPONENT_ENABLED_STATE_DEFAULT : PackageManager.COMPONENT_ENABLED_STATE_DISABLED_USER, 0);
        if (on && !enabled(pm, pkg)) pm.setApplicationEnabledSetting(pkg, PackageManager.COMPONENT_ENABLED_STATE_ENABLED, 0);
        return named(new JSONObject().put("package", pkg).put("enabled", enabled(pm, pkg)), user);
    }

    static boolean enabled(PackageManager pm, String pkg) {
        int s = pm.getApplicationEnabledSetting(pkg);
        if (s == PackageManager.COMPONENT_ENABLED_STATE_DEFAULT) {
            try {
                return pm.getApplicationInfo(pkg, PackageManager.ApplicationInfoFlags.of(PackageManager.MATCH_DISABLED_COMPONENTS)).enabled;
            } catch (PackageManager.NameNotFoundException e) {
                return false;
            }
        }
        return s == PackageManager.COMPONENT_ENABLED_STATE_ENABLED;
    }

    private static String core(Context c, String pkg) throws Exception {
        if (pkg.equals(c.getPackageName())) return "the system app";
        if (CORE.contains(pkg)) return "a core package";
        if (pkg.startsWith("com.android.providers.")) return "a system provider";
        PackageInfo web = WebView.getCurrentWebViewPackage();
        if (web != null && pkg.equals(web.packageName)) return "the WebView provider";
        ApplicationInfo ai = c.getPackageManager().getApplicationInfo(pkg, PackageManager.ApplicationInfoFlags.of(PackageManager.MATCH_DISABLED_COMPONENTS));
        if ((ai.flags & ApplicationInfo.FLAG_PERSISTENT) != 0) return "a persistent app";
        if (ai.uid % 100000 < Process.FIRST_APPLICATION_UID) return "a system uid";
        return null;
    }

    private static JSONObject sizes(Context c, JSONObject p) throws Exception {
        int user = Profiles.named(c, p);
        PackageManager pm = Profiles.pm(c, user);
        List<String> pkgs = new ArrayList<>();
        if (p.has("packages")) {
            JSONArray a = Limits.items(p, "packages");
            for (int i = 0; i < a.length(); i++) {
                String s = a.optString(i, "");
                if (s.isEmpty() || s.length() > Limits.ID) throw new Server.Failure("bad_params", "packages must hold package names");
                if (!pkgs.contains(s)) pkgs.add(s);
            }
        } else {
            for (PackageInfo i : pm.getInstalledPackages(PackageManager.PackageInfoFlags.of(PackageManager.MATCH_DISABLED_COMPONENTS))) pkgs.add(i.packageName);
            Collections.sort(pkgs);
            if (pkgs.size() > MAX_SIZES) pkgs = pkgs.subList(0, MAX_SIZES);
        }
        StorageStatsManager ssm = c.getSystemService(StorageStatsManager.class);
        UserHandle handle = Profiles.of(user);
        JSONArray out = new JSONArray();
        for (String pkg : pkgs) {
            StorageStats s;
            try {
                if (user != 0) Apps.packageUid(c, pkg, user);
                s = ssm.queryStatsForPackage(StorageManager.UUID_DEFAULT, pkg, handle);
            } catch (PackageManager.NameNotFoundException | SecurityException e) {
                continue;
            }
            out.put(new JSONObject().put("package", pkg).put("app", s.getAppBytes())
                    .put("data", Math.max(0, s.getDataBytes() - s.getCacheBytes())).put("cache", s.getCacheBytes()));
        }
        return named(new JSONObject().put("sizes", out), user);
    }

    private static int uid(Context c, String pkg) throws Server.Failure {
        try {
            return c.getPackageManager().getPackageUid(pkg, 0);
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed");
        }
    }

    private static boolean requests(Context c, String pkg, String perm) throws Server.Failure {
        return asked(c, pkg).contains(perm);
    }

    private static boolean opAllowed(Context c, String op, String perm, int uid, String pkg) {
        int mode = c.getSystemService(AppOpsManager.class).unsafeCheckOpRawNoThrow(op, uid, pkg);
        if (mode == AppOpsManager.MODE_DEFAULT) return c.getPackageManager().checkPermission(perm, pkg) == PackageManager.PERMISSION_GRANTED;
        return mode == AppOpsManager.MODE_ALLOWED;
    }

    private static void setOp(Context c, String op, int uid, String pkg, int mode) throws Exception {
        call(AppOpsManager.class.getMethod("setMode", String.class, int.class, String.class, int.class),
                c.getSystemService(AppOpsManager.class), op, uid, pkg, mode);
    }

    private static Object policy(Context c) throws Exception {
        return Class.forName("android.net.NetworkPolicyManager").getMethod("from", Context.class).invoke(null, c);
    }

    private static int rejectMetered() throws Exception {
        return Class.forName("android.net.NetworkPolicyManager").getField("POLICY_REJECT_METERED_BACKGROUND").getInt(null);
    }

    private static boolean backgroundData(Context c, int uid) throws Exception {
        Object npm = policy(c);
        int pol = (int) npm.getClass().getMethod("getUidPolicy", int.class).invoke(npm, uid);
        return (pol & rejectMetered()) == 0;
    }

    private static void setBackgroundData(Context c, int uid, boolean on) throws Exception {
        Object npm = policy(c);
        String method = on ? "removeUidPolicy" : "addUidPolicy";
        long deadline = SystemClock.uptimeMillis() + BG_DATA_SETTLE_MS;
        for (;;) {
            call(npm.getClass().getMethod(method, int.class, int.class), npm, uid, rejectMetered());
            long stableUntil = SystemClock.uptimeMillis() + BG_DATA_STABLE_MS;
            boolean drifted = false;
            while (SystemClock.uptimeMillis() < stableUntil) {
                SystemClock.sleep(50);
                if (backgroundData(c, uid) != on) {
                    drifted = true;
                    break;
                }
            }
            if (!drifted || SystemClock.uptimeMillis() >= deadline) return;
        }
    }

    private static JSONObject access(Context app, JSONObject p) throws Exception {
        int user = Profiles.named(app, p);
        return named(access(Profiles.as(app, user), Apps.installed(app, p, user)), user);
    }

    private static JSONObject access(Context c, String pkg) throws Exception {
        int uid = uid(c, pkg);
        boolean exempt = c.getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(pkg);
        int run = c.getSystemService(AppOpsManager.class).unsafeCheckOpRawNoThrow(OP_RUN_ANY, uid, pkg);
        String battery = exempt ? "unrestricted" : run == AppOpsManager.MODE_IGNORED ? "restricted" : "optimized";
        JSONObject o = new JSONObject().put("package", pkg).put("battery", battery)
                .put("backgroundData", backgroundData(c, uid))
                .put("overlay", opAllowed(c, OP_OVERLAY, OVERLAY, uid, pkg))
                .put("installUnknown", opAllowed(c, OP_INSTALL, INSTALL, uid, pkg));
        boolean links = true;
        List<String> verified = new ArrayList<>(), selected = new ArrayList<>(), domains = new ArrayList<>(), taken = new ArrayList<>();
        DomainVerificationUserState s = domainState(c, pkg);
        if (s != null) {
            links = s.isLinkHandlingAllowed();
            for (Map.Entry<String, Integer> e : s.getHostToStateMap().entrySet()) {
                domains.add(e.getKey());
                if (e.getValue() == DomainVerificationUserState.DOMAIN_STATE_VERIFIED) verified.add(e.getKey());
                if (e.getValue() == DomainVerificationUserState.DOMAIN_STATE_SELECTED) selected.add(e.getKey());
                if (e.getValue() == DomainVerificationUserState.DOMAIN_STATE_NONE && verifiedByOther(c, e.getKey(), pkg)) taken.add(e.getKey());
            }
        }
        Collections.sort(verified);
        Collections.sort(selected);
        Collections.sort(domains);
        Collections.sort(taken);
        boolean all = links && !domains.isEmpty() && verified.size() + selected.size() + taken.size() == domains.size();
        AppOpsManager ops = c.getSystemService(AppOpsManager.class);
        int alarm = ops.unsafeCheckOpRawNoThrow(PermissionPolicy.OP_EXACT_ALARM, uid, pkg);
        boolean alarmRequested = requests(c, pkg, PermissionPolicy.EXACT_ALARM);
        boolean exact = requests(c, pkg, USE_EXACT_ALARM) || alarm == AppOpsManager.MODE_ALLOWED
                || (alarm == AppOpsManager.MODE_DEFAULT && alarmRequested && targetSdk(c, pkg) < 33);
        return o.put("openLinks", links).put("verifiedDomains", new JSONArray(verified))
                .put("links", all).put("domains", new JSONArray(domains)).put("selectedDomains", new JSONArray(selected)).put("takenDomains", new JSONArray(taken))
                .put("overlayRequested", requests(c, pkg, OVERLAY)).put("installUnknownRequested", requests(c, pkg, INSTALL))
                .put("exactAlarm", exact).put("exactAlarmRequested", alarmRequested)
                .put("hibernation", ops.unsafeCheckOpRawNoThrow(PermissionPolicy.OP_HIBERNATION, uid, pkg) != AppOpsManager.MODE_IGNORED)
                .put("fullScreen", opAllowed(c, PermissionPolicy.OP_FULL_SCREEN, PermissionPolicy.FULL_SCREEN, uid, pkg))
                .put("fullScreenRequested", requests(c, pkg, PermissionPolicy.FULL_SCREEN))
                .put("allFiles", opAllowed(c, OP_ALL_FILES, ALL_FILES, uid, pkg)).put("allFilesRequested", requests(c, pkg, ALL_FILES));
    }

    private static DomainVerificationUserState domainState(Context c, String pkg) throws Exception {
        try {
            return c.getSystemService(DomainVerificationManager.class).getDomainVerificationUserState(pkg);
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed");
        }
    }

    private static boolean verifiedByOther(Context c, String host, String pkg) throws Exception {
        DomainVerificationManager dvm = c.getSystemService(DomainVerificationManager.class);
        Collection<?> owners = (Collection<?>) call(DomainVerificationManager.class.getMethod("getOwnersForDomain", String.class), dvm, host);
        if (owners == null) return false;
        for (Object o : owners) {
            Class<?> k = o.getClass();
            if (!pkg.equals(k.getMethod("getPackageName").invoke(o)) && !(Boolean) k.getMethod("isOverrideable").invoke(o)) return true;
        }
        return false;
    }

    private static List<String> selectLinks(Context c, String pkg, boolean on) throws Exception {
        DomainVerificationManager dvm = c.getSystemService(DomainVerificationManager.class);
        DomainVerificationUserState s = domainState(c, pkg);
        Set<String> hosts = new TreeSet<>();
        if (s != null) {
            for (Map.Entry<String, Integer> e : s.getHostToStateMap().entrySet()) {
                int state = e.getValue();
                if (on ? state == DomainVerificationUserState.DOMAIN_STATE_NONE && !verifiedByOther(c, e.getKey(), pkg)
                        : state == DomainVerificationUserState.DOMAIN_STATE_SELECTED) {
                    hosts.add(e.getKey());
                }
            }
        }
        if (on) {
            call(DomainVerificationManager.class.getMethod("setDomainVerificationLinkHandlingAllowed", String.class, boolean.class), dvm, pkg, true);
        }
        List<String> refused = new ArrayList<>();
        if (hosts.isEmpty()) return refused;
        Object id = call(DomainVerificationUserState.class.getMethod("getIdentifier"), s);
        Method select = DomainVerificationManager.class.getMethod("setDomainVerificationUserSelection", UUID.class, Set.class, boolean.class);
        for (String h : hosts) {
            if ((Integer) call(select, dvm, id, Set.of(h), on) != 0) refused.add(h);
        }
        return refused;
    }

    private static int targetSdk(Context c, String pkg) throws Exception {
        return c.getPackageManager().getApplicationInfo(pkg, PackageManager.ApplicationInfoFlags.of(0)).targetSdkVersion;
    }

    private static JSONObject setAccess(Context app, JSONObject p) throws Exception {
        int user = Profiles.named(app, p);
        Context c = Profiles.as(app, user);
        String pkg = target(app, p);
        int uid = uid(c, pkg);
        String battery = null;
        if (p.has("battery")) {
            battery = p.optString("battery", "");
            if (!battery.equals("unrestricted") && !battery.equals("optimized") && !battery.equals("restricted")) {
                throw new Server.Failure("bad_params", "battery must be unrestricted, optimized or restricted");
            }
        }
        if (battery != null && user != 0) ownBattery(c, pkg, battery);
        Boolean data = bool(p, "backgroundData"), overlay = bool(p, "overlay"), install = bool(p, "installUnknown"), links = bool(p, "openLinks");
        Boolean exact = bool(p, "exactAlarm"), hibernation = bool(p, "hibernation"), full = bool(p, "fullScreen"), files = bool(p, "allFiles");
        Boolean select = bool(p, "links");
        if (Boolean.TRUE.equals(select)) {
            DomainVerificationUserState s = domainState(c, pkg);
            if (s == null || s.getHostToStateMap().isEmpty()) throw new Server.Failure("rejected", pkg + " declares no web links");
        }
        if (overlay != null && !requests(c, pkg, OVERLAY)) throw new Server.Failure("rejected", pkg + " doesn't request SYSTEM_ALERT_WINDOW");
        if (exact != null && !requests(c, pkg, PermissionPolicy.EXACT_ALARM)) throw new Server.Failure("rejected", pkg + " doesn't request SCHEDULE_EXACT_ALARM");
        if (full != null && !requests(c, pkg, PermissionPolicy.FULL_SCREEN)) throw new Server.Failure("rejected", pkg + " doesn't request USE_FULL_SCREEN_INTENT");
        if (files != null && !requests(c, pkg, ALL_FILES)) throw new Server.Failure("rejected", pkg + " doesn't request MANAGE_EXTERNAL_STORAGE");
        if (install != null && !requests(c, pkg, INSTALL)) throw new Server.Failure("rejected", pkg + " doesn't request REQUEST_INSTALL_PACKAGES");
        if (data != null) setBackgroundData(c, uid, data);
        if (overlay != null) setOp(c, OP_OVERLAY, uid, pkg, overlay ? AppOpsManager.MODE_ALLOWED : AppOpsManager.MODE_ERRORED);
        if (install != null) setOp(c, OP_INSTALL, uid, pkg, install ? AppOpsManager.MODE_ALLOWED : AppOpsManager.MODE_ERRORED);
        if (links != null) {
            DomainVerificationManager dvm = c.getSystemService(DomainVerificationManager.class);
            call(DomainVerificationManager.class.getMethod("setDomainVerificationLinkHandlingAllowed", String.class, boolean.class), dvm, pkg, links);
        }
        List<String> refused = select == null ? List.of() : selectLinks(c, pkg, select);
        Map<String, String> chosen = new TreeMap<>();
        if (exact != null) chosen.put("exactAlarm", exact.toString());
        if (hibernation != null) chosen.put("hibernation", hibernation.toString());
        if (full != null) chosen.put("fullScreen", full.toString());
        if (files != null) chosen.put("allFiles", files.toString());
        if (battery != null) chosen.put("battery", battery);
        for (Map.Entry<String, String> e : chosen.entrySet()) applyAccess(c, user, pkg, e.getKey(), e.getValue());
        JSONObject now = access(c, pkg);
        boolean stays = battery != null && !battery.equals(now.getString("battery"));
        if (stays) chosen.remove("battery");
        if (!chosen.isEmpty()) PermissionPolicy.chooseAccess(user, pkg, chosen);
        if (stays) {
            throw new Server.Failure("rejected", pkg + " stays " + now.getString("battery") + ": the system keeps it on its allowlist");
        }
        if (!refused.isEmpty()) {
            throw new Server.Failure("rejected", pkg + " can't open " + String.join(", ", refused) + ": another app verified them");
        }
        return named(now, user);
    }

    private static void ownBattery(Context c, String pkg, String value) throws Server.Failure {
        boolean exempt = c.getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(pkg);
        if (exempt == value.equals("unrestricted")) return;
        throw new Server.Failure("rejected", "Android keeps unrestricted battery use for every user of an app at once: "
                + (exempt ? "take it from the main user's " : "give it to the main user's ") + pkg);
    }

    static boolean accessRequested(Context c, String pkg, String name) throws Exception {
        switch (name) {
            case "exactAlarm":
                return requests(c, pkg, PermissionPolicy.EXACT_ALARM);
            case "fullScreen":
                return requests(c, pkg, PermissionPolicy.FULL_SCREEN);
            case "allFiles":
                return requests(c, pkg, ALL_FILES);
            default:
                return true;
        }
    }

    private static String accessOp(String name) {
        switch (name) {
            case "exactAlarm":
                return PermissionPolicy.OP_EXACT_ALARM;
            case "fullScreen":
                return PermissionPolicy.OP_FULL_SCREEN;
            case "allFiles":
                return OP_ALL_FILES;
            default:
                return PermissionPolicy.OP_HIBERNATION;
        }
    }

    static boolean accessIs(Context c, String pkg, String name, String value) throws Exception {
        int uid = uid(c, pkg);
        if (name.equals("battery")) return value.equals(access(c, pkg).getString("battery"));
        int mode = c.getSystemService(AppOpsManager.class).unsafeCheckOpRawNoThrow(accessOp(name), uid, pkg);
        boolean on = value.equals("true");
        if (name.equals("hibernation")) return on == (mode != AppOpsManager.MODE_IGNORED);
        return mode == (on ? AppOpsManager.MODE_ALLOWED : AppOpsManager.MODE_ERRORED);
    }

    static void applyAccess(Context c, int user, String pkg, String name, String value) throws Exception {
        int uid = uid(c, pkg);
        boolean on = value.equals("true");
        switch (name) {
            case "battery":
                if (user != 0) {
                    ownBattery(c, pkg, value);
                    if (!value.equals("unrestricted")) setOp(c, OP_RUN_ANY, uid, pkg, value.equals("restricted") ? AppOpsManager.MODE_IGNORED : AppOpsManager.MODE_ALLOWED);
                    return;
                }
                Class<?> pem = Class.forName("android.os.PowerExemptionManager");
                Object m = c.getSystemService(pem);
                try {
                    call(pem.getMethod(value.equals("unrestricted") ? "addToPermanentAllowList" : "removeFromPermanentAllowList", String.class), m, pkg);
                } catch (Server.Failure f) {
                    throw new Server.Failure("rejected", pkg + " stays unrestricted: the system keeps it on its allowlist");
                }
                setOp(c, OP_RUN_ANY, uid, pkg, value.equals("restricted") ? AppOpsManager.MODE_IGNORED : AppOpsManager.MODE_ALLOWED);
                return;
            case "hibernation":
                setOp(c, accessOp(name), uid, pkg, on ? AppOpsManager.MODE_ALLOWED : AppOpsManager.MODE_IGNORED);
                return;
            default:
                setOp(c, accessOp(name), uid, pkg, on ? AppOpsManager.MODE_ALLOWED : AppOpsManager.MODE_ERRORED);
        }
    }

    private static Object call(Method m, Object target, Object... args) throws Exception {
        try {
            return m.invoke(target, args);
        } catch (InvocationTargetException e) {
            Throwable cause = e.getCause();
            if (cause instanceof SecurityException || cause instanceof UnsupportedOperationException
                    || cause instanceof IllegalArgumentException || cause instanceof IllegalStateException) {
                throw new Server.Failure("rejected", cause.getClass().getSimpleName() + ": " + cause.getMessage());
            }
            if (cause instanceof Exception) throw (Exception) cause;
            throw e;
        }
    }

    private static Boolean bool(JSONObject p, String key) throws Server.Failure {
        if (!p.has(key)) return null;
        Object v = p.opt(key);
        if (!(v instanceof Boolean)) throw new Server.Failure("bad_params", key + " must be true or false");
        return (Boolean) v;
    }

    static JSONObject storage() throws Exception {
        StatFs fs = new StatFs(Environment.getDataDirectory().getPath());
        long total = fs.getTotalBytes(), free = fs.getAvailableBytes();
        return new JSONObject().put("dataBytes", total - free).put("dataTotal", total).put("dataFree", free);
    }
}
