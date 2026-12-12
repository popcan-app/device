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
import android.os.UserHandle;
import android.os.storage.StorageManager;
import android.webkit.WebView;
import java.lang.reflect.InvocationTargetException;
import java.lang.reflect.Method;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import org.json.JSONArray;
import org.json.JSONObject;

final class AppSettings {
    static final String BACKGROUND_LOCATION = "android.permission.ACCESS_BACKGROUND_LOCATION";
    static final String[][] GROUPS = {
        {"contacts", "android.permission.READ_CONTACTS", "android.permission.WRITE_CONTACTS", "android.permission.GET_ACCOUNTS"},
        {"phone", "android.permission.READ_PHONE_STATE", "android.permission.READ_PHONE_NUMBERS", "android.permission.CALL_PHONE",
            "android.permission.ANSWER_PHONE_CALLS", "com.android.voicemail.permission.ADD_VOICEMAIL", "android.permission.USE_SIP",
            "android.permission.ACCEPT_HANDOVER", "android.permission.READ_CALL_LOG", "android.permission.WRITE_CALL_LOG",
            "android.permission.PROCESS_OUTGOING_CALLS"},
        {"sms", "android.permission.SEND_SMS", "android.permission.RECEIVE_SMS", "android.permission.READ_SMS",
            "android.permission.RECEIVE_WAP_PUSH", "android.permission.RECEIVE_MMS", "android.permission.READ_CELL_BROADCASTS"},
        {"calendar", "android.permission.READ_CALENDAR", "android.permission.WRITE_CALENDAR"},
        {"camera", "android.permission.CAMERA"},
        {"mic", "android.permission.RECORD_AUDIO"},
        {"location", "android.permission.ACCESS_FINE_LOCATION", "android.permission.ACCESS_COARSE_LOCATION", BACKGROUND_LOCATION},
        {"files", "android.permission.READ_EXTERNAL_STORAGE", "android.permission.WRITE_EXTERNAL_STORAGE", "android.permission.READ_MEDIA_IMAGES",
            "android.permission.READ_MEDIA_VIDEO", "android.permission.READ_MEDIA_AUDIO", "android.permission.READ_MEDIA_VISUAL_USER_SELECTED",
            "android.permission.ACCESS_MEDIA_LOCATION"},
        {"notifications", "android.permission.POST_NOTIFICATIONS"},
        {"nearby", "android.permission.BLUETOOTH_SCAN", "android.permission.BLUETOOTH_CONNECT", "android.permission.BLUETOOTH_ADVERTISE",
            "android.permission.NEARBY_WIFI_DEVICES", "android.permission.UWB_RANGING", "android.permission.RANGING"},
    };
    private static final Set<String> LEVELS = Set.of(Levels.ALLOW, Levels.USE, Levels.ASK, Levels.DENY);
    static final Set<String> CORE = Set.of("android", "com.android.systemui", "com.android.shell", "com.android.permissioncontroller",
            "com.android.webview", "com.android.networkstack", "com.android.networkstack.tethering", "com.android.packageinstaller",
            "com.android.inputdevices", "com.android.externalstorage", "com.android.server.telecom", "com.android.location.fused",
            Browser.CHROMIUM);
    private static final String OP_RUN_ANY = "android:run_any_in_background";
    private static final String OP_OVERLAY = "android:system_alert_window";
    private static final String OP_INSTALL = "android:request_install_packages";
    private static final String OVERLAY = "android.permission.SYSTEM_ALERT_WINDOW";
    private static final String INSTALL = "android.permission.REQUEST_INSTALL_PACKAGES";
    private static final int MAX_SIZES = 1000;

    private AppSettings() {}

    static void features(JSONArray f) {
        f.put("appPermissions").put("appEnabled").put("appSizes").put("appAccess").put("packageExport").put("packageSigners")
                .put("imeSuppress").put("deviceStorage").put("appColors");
    }

    static Server.Handler handler(App app, String method) {
        switch (method) {
            case "apps.permissions":
                return p -> permissions(app, Apps.installed(app, p));
            case "apps.permissions.set":
                return p -> setPermission(app, p);
            case "apps.enabled.set":
                return p -> setEnabled(app, p);
            case "apps.sizes":
                return p -> sizes(app, p);
            case "apps.access":
                return p -> access(app, Apps.installed(app, p));
            case "apps.access.set":
                return p -> setAccess(app, p);
            case "packages.export":
                return p -> Export.describe(app, Limits.id(p, "package"));
            case "ime.suppress":
                return Ime::suppress;
            case "device.storage":
                return p -> storage();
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

    private static List<Group> requested(Context c, String pkg, List<String> missing) throws Exception {
        PackageManager pm = c.getPackageManager();
        PackageInfo pi = pm.getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS));
        Set<String> asked = new HashSet<>(pi.requestedPermissions == null ? List.of() : Arrays.asList(pi.requestedPermissions));
        List<Group> out = new ArrayList<>();
        for (String[] g : GROUPS) {
            Group group = new Group(g[0]);
            for (int i = 1; i < g.length; i++) {
                if (!asked.contains(g[i]) || !runtime(pm, g[i])) continue;
                if (g[i].equals(BACKGROUND_LOCATION)) group.background = g[i];
                else group.foreground.add(g[i]);
            }
            if (group.foreground.isEmpty()) missing.add(g[0]);
            else out.add(group);
        }
        return out;
    }

    private static boolean runtime(PackageManager pm, String perm) {
        try {
            return pm.getPermissionInfo(perm, 0).getProtection() == android.content.pm.PermissionInfo.PROTECTION_DANGEROUS;
        } catch (PackageManager.NameNotFoundException e) {
            return false;
        }
    }

    private static int flagsOf(PackageManager pm, String perm, String pkg) throws Exception {
        Method m = PackageManager.class.getMethod("getPermissionFlags", String.class, String.class, UserHandle.class);
        return (int) call(m, pm, perm, pkg, Process.myUserHandle());
    }

    private static List<String> levels(Group g) {
        return Levels.choices(g.name, g.background != null);
    }

    private static JSONObject level(Context c, String pkg, Group g) throws Exception {
        PackageManager pm = c.getPackageManager();
        int fixedMask = flag("FLAG_PERMISSION_POLICY_FIXED") | flag("FLAG_PERMISSION_SYSTEM_FIXED");
        int oneTimeFlag = flag("FLAG_PERMISSION_ONE_TIME");
        int userFixedFlag = flag("FLAG_PERMISSION_USER_FIXED");
        boolean granted = false, oneTime = false, userFixed = false, fixed = false;
        for (String perm : g.foreground) {
            int f = flagsOf(pm, perm, pkg);
            if (pm.checkPermission(perm, pkg) == PackageManager.PERMISSION_GRANTED) granted = true;
            oneTime |= (f & oneTimeFlag) != 0;
            userFixed |= (f & userFixedFlag) != 0;
            fixed |= (f & fixedMask) != 0;
        }
        boolean background = g.background != null && pm.checkPermission(g.background, pkg) == PackageManager.PERMISSION_GRANTED;
        if (g.background != null) fixed |= (flagsOf(pm, g.background, pkg) & fixedMask) != 0;
        String level = Levels.level(g.name, g.background != null, granted, background, oneTime, userFixed);
        JSONObject o = new JSONObject().put("group", g.name).put("level", level).put("levels", new JSONArray(levels(g)));
        if (fixed) o.put("fixed", true);
        return o;
    }

    static JSONObject permissions(Context c, String pkg) throws Exception {
        List<String> missing = new ArrayList<>();
        JSONArray out = new JSONArray();
        for (Group g : requested(c, pkg, missing)) out.put(level(c, pkg, g));
        return new JSONObject().put("package", pkg).put("permissions", out).put("notRequested", new JSONArray(missing));
    }

    static JSONObject setPermission(Context c, JSONObject p) throws Exception {
        String pkg = target(c, p);
        String name = Limits.id(p, "group");
        String lv = Limits.id(p, "level");
        if (!LEVELS.contains(lv)) throw new Server.Failure("bad_params", "level must be allow, use, ask or deny");
        if (Arrays.stream(GROUPS).noneMatch(g -> g[0].equals(name))) throw new Server.Failure("bad_params", "unknown group " + name);
        Group g = null;
        for (Group x : requested(c, pkg, new ArrayList<>())) if (x.name.equals(name)) g = x;
        if (g == null) throw new Server.Failure("not_found", pkg + " doesn't request " + name);
        if (!levels(g).contains(lv)) throw new Server.Failure("bad_params", name + " has no level " + lv + " for " + pkg);
        if (level(c, pkg, g).optBoolean("fixed")) throw new Server.Failure("rejected", name + " is fixed by policy or the system");
        PackageManager pm = c.getPackageManager();
        UserHandle user = Process.myUserHandle();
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
        String now = level(c, pkg, g).getString("level");
        if (!now.equals(lv)) throw new Server.Failure("rejected", name + " of " + pkg + " stays " + now);
        return permissions(c, pkg);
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

    static JSONObject setEnabled(Context c, JSONObject p) throws Exception {
        String pkg = target(c, p);
        Object v = p.opt("enabled");
        if (!(v instanceof Boolean)) throw new Server.Failure("bad_params", "enabled must be true or false");
        boolean on = (Boolean) v;
        PackageManager pm = c.getPackageManager();
        if (!on) {
            String why = core(c, pkg);
            if (why != null) throw new Server.Failure("rejected", pkg + " can't be disabled: " + why);
        }
        pm.setApplicationEnabledSetting(pkg, on ? PackageManager.COMPONENT_ENABLED_STATE_DEFAULT : PackageManager.COMPONENT_ENABLED_STATE_DISABLED_USER, 0);
        if (on && !enabled(pm, pkg)) pm.setApplicationEnabledSetting(pkg, PackageManager.COMPONENT_ENABLED_STATE_ENABLED, 0);
        return new JSONObject().put("package", pkg).put("enabled", enabled(pm, pkg));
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
        if (ai.uid < Process.FIRST_APPLICATION_UID) return "a system uid";
        return null;
    }

    static JSONObject sizes(Context c, JSONObject p) throws Exception {
        PackageManager pm = c.getPackageManager();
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
        UserHandle user = Process.myUserHandle();
        JSONArray out = new JSONArray();
        for (String pkg : pkgs) {
            StorageStats s;
            try {
                s = ssm.queryStatsForPackage(StorageManager.UUID_DEFAULT, pkg, user);
            } catch (PackageManager.NameNotFoundException | SecurityException e) {
                continue;
            }
            out.put(new JSONObject().put("package", pkg).put("app", s.getAppBytes())
                    .put("data", Math.max(0, s.getDataBytes() - s.getCacheBytes())).put("cache", s.getCacheBytes()));
        }
        return new JSONObject().put("sizes", out);
    }

    private static int uid(Context c, String pkg) throws Server.Failure {
        try {
            return c.getPackageManager().getPackageUid(pkg, 0);
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed");
        }
    }

    private static boolean requests(Context c, String pkg, String perm) throws Exception {
        PackageInfo pi = c.getPackageManager().getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS));
        return pi.requestedPermissions != null && Arrays.asList(pi.requestedPermissions).contains(perm);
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

    static JSONObject access(Context c, String pkg) throws Exception {
        int uid = uid(c, pkg);
        boolean exempt = c.getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(pkg);
        int run = c.getSystemService(AppOpsManager.class).unsafeCheckOpRawNoThrow(OP_RUN_ANY, uid, pkg);
        String battery = exempt ? "unrestricted" : run == AppOpsManager.MODE_IGNORED ? "restricted" : "optimized";
        Object npm = policy(c);
        int pol = (int) npm.getClass().getMethod("getUidPolicy", int.class).invoke(npm, uid);
        JSONObject o = new JSONObject().put("package", pkg).put("battery", battery)
                .put("backgroundData", (pol & rejectMetered()) == 0)
                .put("overlay", opAllowed(c, OP_OVERLAY, OVERLAY, uid, pkg))
                .put("installUnknown", opAllowed(c, OP_INSTALL, INSTALL, uid, pkg));
        boolean links = true;
        List<String> verified = new ArrayList<>();
        try {
            DomainVerificationUserState s = c.getSystemService(DomainVerificationManager.class).getDomainVerificationUserState(pkg);
            if (s != null) {
                links = s.isLinkHandlingAllowed();
                for (Map.Entry<String, Integer> e : s.getHostToStateMap().entrySet()) {
                    if (e.getValue() == DomainVerificationUserState.DOMAIN_STATE_VERIFIED) verified.add(e.getKey());
                }
            }
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed");
        }
        Collections.sort(verified);
        return o.put("openLinks", links).put("verifiedDomains", new JSONArray(verified))
                .put("overlayRequested", requests(c, pkg, OVERLAY)).put("installUnknownRequested", requests(c, pkg, INSTALL));
    }

    static JSONObject setAccess(Context c, JSONObject p) throws Exception {
        String pkg = target(c, p);
        int uid = uid(c, pkg);
        String battery = null;
        if (p.has("battery")) {
            battery = p.optString("battery", "");
            if (!battery.equals("unrestricted") && !battery.equals("optimized") && !battery.equals("restricted")) {
                throw new Server.Failure("bad_params", "battery must be unrestricted, optimized or restricted");
            }
        }
        Boolean data = bool(p, "backgroundData"), overlay = bool(p, "overlay"), install = bool(p, "installUnknown"), links = bool(p, "openLinks");
        if (overlay != null && !requests(c, pkg, OVERLAY)) throw new Server.Failure("rejected", pkg + " doesn't request SYSTEM_ALERT_WINDOW");
        if (install != null && !requests(c, pkg, INSTALL)) throw new Server.Failure("rejected", pkg + " doesn't request REQUEST_INSTALL_PACKAGES");
        if (data != null) {
            Object npm = policy(c);
            call(npm.getClass().getMethod(data ? "removeUidPolicy" : "addUidPolicy", int.class, int.class), npm, uid, rejectMetered());
        }
        if (overlay != null) setOp(c, OP_OVERLAY, uid, pkg, overlay ? AppOpsManager.MODE_ALLOWED : AppOpsManager.MODE_ERRORED);
        if (install != null) setOp(c, OP_INSTALL, uid, pkg, install ? AppOpsManager.MODE_ALLOWED : AppOpsManager.MODE_ERRORED);
        if (links != null) {
            DomainVerificationManager dvm = c.getSystemService(DomainVerificationManager.class);
            call(DomainVerificationManager.class.getMethod("setDomainVerificationLinkHandlingAllowed", String.class, boolean.class), dvm, pkg, links);
        }
        if (battery != null) {
            Class<?> pem = Class.forName("android.os.PowerExemptionManager");
            Object m = c.getSystemService(pem);
            try {
                call(pem.getMethod(battery.equals("unrestricted") ? "addToPermanentAllowList" : "removeFromPermanentAllowList", String.class), m, pkg);
            } catch (Server.Failure f) {
                throw new Server.Failure("rejected", pkg + " stays unrestricted: the system keeps it on its allowlist");
            }
            setOp(c, OP_RUN_ANY, uid, pkg, battery.equals("restricted") ? AppOpsManager.MODE_IGNORED : AppOpsManager.MODE_ALLOWED);
        }
        JSONObject now = access(c, pkg);
        if (battery != null && !battery.equals(now.getString("battery"))) {
            throw new Server.Failure("rejected", pkg + " stays " + now.getString("battery") + ": the system keeps it on its allowlist");
        }
        return now;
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
