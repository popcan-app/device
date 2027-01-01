package app.popcan.device;

import android.app.ActivityManager;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.content.res.Resources;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.drawable.AdaptiveIconDrawable;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.Drawable;
import android.util.Base64;
import android.util.Log;
import android.util.TypedValue;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import org.json.JSONArray;
import org.json.JSONObject;

final class Apps {
    static final Set<String> HIDDEN = Set.of("com.android.settings", "com.android.contacts", "com.android.calendar");
    private static final ComponentName SETTINGS_LAUNCHER = new ComponentName("com.android.settings", "com.android.settings.Settings");
    private static final int ICON_PX = 192;
    static final int MAX_USER = 999;

    static void hideSettings(Context c) {
        try {
            c.getPackageManager().setComponentEnabledSetting(SETTINGS_LAUNCHER,
                    PackageManager.COMPONENT_ENABLED_STATE_DISABLED, PackageManager.DONT_KILL_APP);
        } catch (IllegalArgumentException | SecurityException e) {
            Log.w(App.TAG, "hide settings: " + e);
        }
    }

    static int user(JSONObject p) throws Server.Failure {
        if (!p.has("user")) return 0;
        int u = p.optInt("user", -1);
        if (u < 0 || u > MAX_USER) throw new Server.Failure("bad_params", "user must be 0 to " + MAX_USER);
        return u;
    }

    private static JSONObject of(int user, JSONObject out) throws Exception {
        return user == 0 ? out : out.put("user", user);
    }

    static int packageUid(Context c, String pkg, int user) throws PackageManager.NameNotFoundException {
        if (user == 0) return c.getPackageManager().getPackageUid(pkg, 0);
        try {
            return (Integer) PackageManager.class.getMethod("getPackageUidAsUser", String.class, int.class, int.class)
                    .invoke(c.getPackageManager(), pkg, 0, user);
        } catch (java.lang.reflect.InvocationTargetException e) {
            if (e.getCause() instanceof PackageManager.NameNotFoundException) {
                throw (PackageManager.NameNotFoundException) e.getCause();
            }
            throw new PackageManager.NameNotFoundException(pkg);
        } catch (ReflectiveOperationException e) {
            throw new PackageManager.NameNotFoundException(pkg);
        }
    }

    private static List<ResolveInfo> launchable(PackageManager pm, int user, String pkg) {
        Intent i = new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER);
        if (pkg != null) i.setPackage(pkg);
        return pm.queryIntentActivities(i, user == 0 ? 0 : PackageManager.MATCH_DIRECT_BOOT_AWARE | PackageManager.MATCH_DIRECT_BOOT_UNAWARE);
    }

    static JSONObject list(Context c, JSONObject p) throws Exception {
        boolean all = p.optBoolean("includeHidden", false);
        int user = Profiles.named(c, p);
        PackageManager pm = Profiles.pm(c, user);
        List<JSONObject> apps = new ArrayList<>();
        Set<String> running = runningPackages(c, user);
        for (ResolveInfo ri : launchable(pm, user, null)) {
            if (user != 0 && Intents.leaves(ri)) continue;
            String pkg = ri.activityInfo.packageName;
            boolean hidden = HIDDEN.contains(pkg);
            if (hidden && !all) continue;
            JSONObject a = new JSONObject();
            a.put("package", pkg);
            a.put("activity", ri.activityInfo.name);
            a.put("label", String.valueOf(ri.loadLabel(pm)));
            a.put("system", (ri.activityInfo.applicationInfo.flags & ApplicationInfo.FLAG_SYSTEM) != 0);
            if (all) a.put("hidden", hidden);
            a.put("running", running.contains(pkg));
            apps.add(a);
        }
        Collections.sort(apps, (x, y) -> {
            int k = x.optString("package").compareTo(y.optString("package"));
            return k != 0 ? k : x.optString("activity").compareTo(y.optString("activity"));
        });
        return of(user, new JSONObject().put("apps", new JSONArray(apps)));
    }

    static JSONObject icon(Context c, JSONObject p) throws Exception {
        String pkg = p.getString("package");
        int user = Profiles.named(c, p);
        if (user != 0) installed(c, p, user);
        PackageManager pm = Profiles.pm(c, user);
        List<ResolveInfo> l = launchable(pm, user, pkg);
        Drawable d;
        try {
            d = l.isEmpty() ? pm.getApplicationIcon(pkg) : l.get(0).loadIcon(pm);
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", "no such package");
        }
        Bitmap b = Bitmap.createBitmap(ICON_PX, ICON_PX, Bitmap.Config.ARGB_8888);
        Canvas canvas = new Canvas(b);
        d.setBounds(0, 0, ICON_PX, ICON_PX);
        d.draw(canvas);
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        b.compress(Bitmap.CompressFormat.PNG, 100, out);
        b.recycle();
        return of(user, new JSONObject().put("package", pkg).put("png", Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP)));
    }

    static JSONObject colors(Context c, JSONObject p) throws Exception {
        int user = Profiles.named(c, p);
        String pkg = installed(c, p, user);
        PackageManager pm = Profiles.pm(c, user);
        List<ResolveInfo> l = launchable(pm, user, pkg);
        JSONObject out = of(user, new JSONObject().put("package", pkg));
        Drawable icon;
        int theme;
        try {
            ApplicationInfo ai = pm.getApplicationInfo(pkg, 0);
            theme = l.isEmpty() ? ai.theme : l.get(0).activityInfo.getThemeResource();
            icon = l.isEmpty() ? pm.getApplicationIcon(pkg) : l.get(0).loadIcon(pm);
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed");
        }
        if (theme != 0) {
            try {
                Resources r = Profiles.as(c, user).createPackageContext(pkg, 0).getResources();
                Resources.Theme t = r.newTheme();
                t.applyStyle(theme, true);
                putColor(out, "primary", declared(r, t, pkg, "colorPrimary", android.R.attr.colorPrimary));
                putColor(out, "accent", declared(r, t, pkg, "colorAccent", android.R.attr.colorAccent));
                if (!out.has("accent")) putColor(out, "accent", declared(r, t, pkg, "colorSecondary", 0));
            } catch (PackageManager.NameNotFoundException | RuntimeException e) {
                Log.w(App.TAG, "theme colors of " + pkg + ": " + e);
            }
        }
        if (icon instanceof AdaptiveIconDrawable) {
            Drawable bg = ((AdaptiveIconDrawable) icon).getBackground();
            if (bg instanceof ColorDrawable) putColor(out, "background", ((ColorDrawable) bg).getColor());
        }
        return out;
    }

    private static final String[] LIBRARY_STYLES = {
        "Base.", "Platform.", "ThemeOverlay.", "Theme.AppCompat", "Theme.MaterialComponents", "Theme.Material3", "Theme.Design",
    };

    private static Integer declared(Resources r, Resources.Theme t, String pkg, String appAttr, int platformAttr) {
        int own = r.getIdentifier(appAttr, "attr", pkg);
        for (int attr : new int[] {own, platformAttr}) {
            if (attr == 0) continue;
            TypedValue v = new TypedValue();
            if (!t.resolveAttribute(attr, v, true)) continue;
            if (v.type < TypedValue.TYPE_FIRST_COLOR_INT || v.type > TypedValue.TYPE_LAST_COLOR_INT) continue;
            if (!fromApp(r, v.sourceResourceId)) continue;
            return v.data;
        }
        return null;
    }

    private static boolean fromApp(Resources r, int style) {
        if (style == 0 || (style >>> 24) != 0x7f) return false;
        String name;
        try {
            name = r.getResourceEntryName(style);
        } catch (Resources.NotFoundException e) {
            return false;
        }
        for (String lib : LIBRARY_STYLES) if (name.startsWith(lib)) return false;
        return true;
    }

    private static void putColor(JSONObject out, String key, Integer argb) throws Exception {
        if (argb == null || (argb >>> 24) < 0x80) return;
        out.put(key, String.format("#%06x", argb & 0xffffff));
    }

    static String installed(Context c, JSONObject p) throws Server.Failure {
        return installed(c, p, user(p));
    }

    static String installed(Context c, JSONObject p, int user) throws Server.Failure {
        String pkg = Limits.id(p, "package");
        try {
            packageUid(c, pkg, user);
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed" + (user != 0 ? " in user " + user : ""));
        }
        return pkg;
    }

    private static String target(Context c, JSONObject p) throws Server.Failure {
        int user = user(p);
        String pkg = installed(c, p, user);
        if (pkg.equals(c.getPackageName())) throw new Server.Failure("rejected", "the system app can't do that to itself");
        return pkg;
    }

    static void forceStop(Context c, String pkg) throws Server.Failure {
        forceStop(c, pkg, 0);
    }

    static void forceStop(Context c, String pkg, int user) throws Server.Failure {
        try {
            if (user == 0) {
                ActivityManager.class.getMethod("forceStopPackage", String.class).invoke(c.getSystemService(ActivityManager.class), pkg);
            } else {
                ActivityManager.class.getMethod("forceStopPackageAsUserEvenWhenStopping", String.class, int.class)
                        .invoke(c.getSystemService(ActivityManager.class), pkg, user);
            }
        } catch (ReflectiveOperationException e) {
            throw new Server.Failure("internal", "force-stop " + pkg + ": " + e.getCause());
        }
    }

    static JSONObject launch(Context c, JSONObject p) throws Exception {
        JSONObject q = new JSONObject(p.toString());
        if (!q.has("display")) q.put("display", 0);
        int user = user(q);
        installed(c, q, user);
        return Displays.launch(c, q).put("package", q.getString("package")).put("display", q.getInt("display"));
    }

    static JSONObject stop(Context c, JSONObject p) throws Exception {
        int user = user(p);
        String pkg = target(c, p);
        forceStop(c, pkg, user);
        JSONObject out = new JSONObject().put("package", pkg);
        if (user != 0) out.put("user", user);
        return out;
    }

    static JSONObject freeze(Context c, JSONObject p) throws Exception {
        int user = user(p);
        String pkg = target(c, p);
        boolean frozen = p.optBoolean("frozen", true);
        int uid = packageUid(c, pkg, user);
        if (uid % 100000 < 10000) throw new Server.Failure("rejected", "cannot freeze system package " + pkg);
        JSONObject req = new JSONObject().put("op", "freeze").put("package", pkg).put("frozen", frozen);
        if (user != 0) req.put("user", user);
        JSONObject r = DataHelper.call(req, 10000);
        JSONArray pids = r.optJSONArray("pids");
        if (pids == null) pids = new JSONArray();
        JSONObject out = new JSONObject().put("package", pkg).put("frozen", frozen).put("pids", pids);
        if (user != 0) out.put("user", user);
        return out;
    }

    static JSONObject clearData(Context c, JSONObject p) throws Exception {
        int user = user(p);
        String pkg = target(c, p);
        if (user == 0) DeviceControl.shell("package", "clear", pkg);
        else DeviceControl.shell("package", "clear", "--user", String.valueOf(user), pkg);
        JSONObject out = new JSONObject().put("package", pkg);
        if (user != 0) out.put("user", user);
        return out;
    }

    static JSONObject clearCache(Context c, JSONObject p) throws Exception {
        int user = user(p);
        String pkg = target(c, p);
        if (user == 0) DeviceControl.shell("package", "clear", "--cache-only", pkg);
        else DeviceControl.shell("package", "clear", "--user", String.valueOf(user), "--cache-only", pkg);
        JSONObject out = new JSONObject().put("package", pkg);
        if (user != 0) out.put("user", user);
        return out;
    }

    private static Set<String> runningPackages(Context c, int user) {
        Set<String> out = new HashSet<>();
        List<ActivityManager.RunningAppProcessInfo> l = c.getSystemService(ActivityManager.class).getRunningAppProcesses();
        if (l != null) for (ActivityManager.RunningAppProcessInfo i : l) if (i.pkgList != null && i.uid / 100000 == user) out.addAll(Arrays.asList(i.pkgList));
        return out;
    }

    static boolean runs(Context c, String pkg, int user) {
        return runningPackages(c, user).contains(pkg);
    }

    private static boolean frozen(int uid, int pid) {
        for (String parent : new String[] {"/sys/fs/cgroup/apps/", "/sys/fs/cgroup/"}) {
            try {
                return new String(Files.readAllBytes(Paths.get(parent + "uid_" + uid + "/pid_" + pid + "/cgroup.freeze")), StandardCharsets.US_ASCII).trim().equals("1");
            } catch (IOException e) {
                continue;
            }
        }
        return false;
    }

    static JSONObject running(Context c, JSONObject p) throws Exception {
        String only = p.has("package") ? Limits.id(p, "package") : null;
        Integer filterUser = p.has("user") ? user(p) : null;
        List<ActivityManager.RunningAppProcessInfo> l = c.getSystemService(ActivityManager.class).getRunningAppProcesses();
        List<JSONObject> out = new ArrayList<>();
        if (l != null) {
            for (ActivityManager.RunningAppProcessInfo i : l) {
                int u = i.uid / 100000;
                if (filterUser != null && u != filterUser) continue;
                List<String> pkgs = i.pkgList == null ? new ArrayList<>() : new ArrayList<>(Arrays.asList(i.pkgList));
                if (only != null && !pkgs.contains(only)) continue;
                Collections.sort(pkgs);
                JSONObject row = new JSONObject().put("process", i.processName).put("pid", i.pid).put("uid", i.uid)
                        .put("packages", new JSONArray(pkgs)).put("importance", i.importance);
                if (u != 0) row.put("user", u);
                if (frozen(i.uid, i.pid)) row.put("frozen", true);
                out.add(row);
            }
        }
        Collections.sort(out, (x, y) -> Integer.compare(x.optInt("pid"), y.optInt("pid")));
        return new JSONObject().put("processes", new JSONArray(out));
    }
}
