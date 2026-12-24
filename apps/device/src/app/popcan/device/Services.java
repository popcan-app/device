package app.popcan.device;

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
import android.os.SystemClock;
import android.os.SystemProperties;
import android.os.UserHandle;
import android.util.Log;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.lang.reflect.InvocationTargetException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.ArrayList;
import java.util.List;
import org.json.JSONArray;
import org.json.JSONObject;

final class Services {
    static final String GMS = "com.google.android.gms";
    static final String VENDING = "com.android.vending";
    static final String STORE = "app.popcan.store";
    private static final String SIGN = "android.permission.FAKE_PACKAGE_SIGNATURE";
    private static final List<String> MICROG = List.of(GMS, VENDING);
    private static final List<String> LOCATION = List.of("android.permission.ACCESS_FINE_LOCATION",
            "android.permission.ACCESS_COARSE_LOCATION", "android.permission.ACCESS_BACKGROUND_LOCATION");
    private static final long STOP_TIMEOUT_MS = 10000;

    private static Context ctx;
    private static Handler work;

    private Services() {}

    static void start(Context c) {
        ctx = c.getApplicationContext();
        HandlerThread t = new HandlerThread("popcan-services");
        t.start();
        work = new Handler(t.getLooper());
        IntentFilter f = new IntentFilter();
        f.addAction(Intent.ACTION_PACKAGE_ADDED);
        f.addAction(Intent.ACTION_PACKAGE_REMOVED);
        f.addAction(Intent.ACTION_PACKAGE_CHANGED);
        f.addDataScheme("package");
        for (String pkg : List.of(GMS, VENDING, STORE)) f.addDataSchemeSpecificPart(pkg, android.os.PatternMatcher.PATTERN_LITERAL);
        ctx.registerReceiver(new BroadcastReceiver() {
            @Override
            public void onReceive(Context c, Intent i) {
                reconcile();
            }
        }, f, null, work, Context.RECEIVER_NOT_EXPORTED);
        work.post(Services::reconcile);
    }

    static boolean managed(String pkg) {
        return MICROG.contains(pkg) || STORE.equals(pkg);
    }

    static boolean available() {
        return jar() && inImage(GMS) && inImage(VENDING) && inImage(STORE);
    }

    static boolean jar() {
        return "1".equals(SystemProperties.get("sys.popcan.services_jar", ""));
    }

    static void features(JSONArray f) {
        if (!available()) return;
        f.put("services").put("googleAccounts");
        Store.features(f);
    }

    static boolean microg() {
        return word().microg;
    }

    static boolean store() {
        return word().store;
    }

    static JSONObject state(JSONObject p) throws Exception {
        require();
        ServicesWord w = word();
        JSONObject versions = new JSONObject();
        for (String pkg : List.of(GMS, VENDING, STORE)) {
            PackageInfo pi = info(pkg, 0);
            if (pi != null) versions.put(pkg, pi.versionName);
        }
        return new JSONObject().put("microg", w.microg).put("store", w.store).put("push", DeviceControl.gcmMode(ctx)).put("versions", versions);
    }

    static JSONObject configure(JSONObject p) throws Exception {
        require();
        Boolean microg = bool(p, "microg"), store = bool(p, "store");
        if (microg == null && store == null) throw new Server.Failure("bad_params", "microg or store is required");
        synchronized (Profiles.class) {
            ServicesWord before = word(), next = before.with(microg, store);
            save(next);
            try {
                apply(next);
            } catch (Exception e) {
                ServicesWord safe = before.and(next);
                save(safe);
                try {
                    apply(safe);
                } catch (Exception again) {
                    Log.w(App.TAG, "services: " + again);
                }
                if (!safe.equals(before)) Server.emit("services.changed", state(p));
                throw e instanceof Server.Failure ? e : new Server.Failure("internal", "services: " + e);
            }
            JSONObject s = state(p);
            if (!next.equals(before)) Server.emit("services.changed", s);
            return s;
        }
    }

    static void reconcile() {
        if (!available()) return;
        synchronized (Profiles.class) {
            try {
                apply(word());
            } catch (Exception e) {
                Log.w(App.TAG, "services: " + e);
            }
        }
    }

    static void applyUser(int user) throws Exception {
        if (ctx == null || !available() || !word().microg) return;
        for (String pkg : MICROG) prepare(pkg, user);
        if (user == 0) for (String pkg : MICROG) battery(pkg, true);
        for (String pkg : MICROG) enable(pkg, user);
    }

    private static void apply(ServicesWord w) throws Exception {
        DeviceControl.applyGcm(ctx, w.microg);
        List<String> off = new ArrayList<>();
        if (!w.microg) off.addAll(MICROG);
        if (!w.store) {
            off.add(STORE);
            Store.off();
        }
        for (int user : Profiles.withRemoved(ctx)) {
            try {
                disable(off, user);
            } catch (Exception e) {
                if (Profiles.withRemoved(ctx).contains(user)) throw e;
            }
        }
        if (w.microg) {
            applyUser(0);
            for (int u : Profiles.cloneUsers(ctx)) applyUser(u);
        } else {
            for (String pkg : MICROG) battery(pkg, false);
            Profiles.dropMcsStandby(ctx);
        }
        if (w.store) {
            prepare(STORE, 0);
            enable(STORE, 0);
        }
        stop(off);
    }

    private static void prepare(String pkg, int user) throws Exception {
        PackageManager pm = pm(user);
        if (info(pkg, user) == null) {
            int status = (Integer) call(PackageManager.class.getMethod("installExistingPackageAsUser", String.class, int.class), pm, pkg, user);
            if (status != 1) throw new Server.Failure("rejected", "can't install " + pkg + " for user " + user + ": " + status);
        }
        if (MICROG.contains(pkg)) permission("grantRuntimePermission", pkg, SIGN, user);
        if (enabled(pkg, user)) return;
        if (pkg.equals(GMS)) {
            for (String perm : LOCATION) if (!chosen(pm, pkg, perm, user)) permission("grantRuntimePermission", pkg, perm, user);
        }
        Object ipm = Class.forName("android.app.AppGlobals").getMethod("getPackageManager").invoke(null);
        call(Class.forName("android.content.pm.IPackageManager").getMethod("setPackageStoppedState", String.class, boolean.class, int.class), ipm, pkg, false, user);
    }

    private static void enable(String pkg, int user) throws Exception {
        if (enabled(pkg, user)) return;
        pm(user).setApplicationEnabledSetting(pkg, PackageManager.COMPONENT_ENABLED_STATE_ENABLED, 0);
        if (!enabled(pkg, user)) throw new Server.Failure("rejected", pkg + " stays off for user " + user);
    }

    private static void disable(List<String> pkgs, int user) throws Exception {
        for (String pkg : pkgs) {
            if (info(pkg, user) == null) continue;
            if (MICROG.contains(pkg)) permission("revokeRuntimePermission", pkg, SIGN, user);
            if (!enabled(pkg, user)) continue;
            pm(user).setApplicationEnabledSetting(pkg, PackageManager.COMPONENT_ENABLED_STATE_DISABLED, 0);
            if (enabled(pkg, user)) throw new Server.Failure("rejected", pkg + " stays on for user " + user);
            Apps.forceStop(ctx, pkg, user);
        }
    }

    private static void stop(List<String> pkgs) throws Exception {
        long deadline = SystemClock.uptimeMillis() + STOP_TIMEOUT_MS;
        while (true) {
            String left = null;
            for (String pkg : pkgs) {
                JSONArray running = Apps.running(ctx, new JSONObject().put("package", pkg)).getJSONArray("processes");
                for (int i = 0; i < running.length(); i++) {
                    left = pkg;
                    Apps.forceStop(ctx, pkg, running.getJSONObject(i).optInt("user"));
                }
            }
            if (left == null) return;
            if (SystemClock.uptimeMillis() > deadline) throw new Server.Failure("timeout", left + " is off but still has a process");
            SystemClock.sleep(100);
        }
    }

    private static void battery(String pkg, boolean free) throws Exception {
        if (info(pkg, 0) == null || ctx.getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(pkg) == free) return;
        AppSettings.applyAccess(ctx, 0, pkg, "battery", free ? "unrestricted" : "optimized");
    }

    private static boolean chosen(PackageManager pm, String pkg, String perm, int user) throws Exception {
        int flags = (Integer) call(PackageManager.class.getMethod("getPermissionFlags", String.class, String.class, UserHandle.class), pm, perm, pkg, Profiles.of(user));
        int mask = PackageManager.class.getField("FLAG_PERMISSION_USER_SET").getInt(null) | PackageManager.class.getField("FLAG_PERMISSION_USER_FIXED").getInt(null);
        return (flags & mask) != 0;
    }

    private static void permission(String method, String pkg, String perm, int user) throws Exception {
        PackageManager pm = pm(user);
        boolean granted = pm.checkPermission(perm, pkg) == PackageManager.PERMISSION_GRANTED;
        if (granted == method.startsWith("grant")) return;
        call(PackageManager.class.getMethod(method, String.class, String.class, UserHandle.class), pm, pkg, perm, Profiles.of(user));
    }

    private static PackageManager pm(int user) throws Exception {
        return Profiles.pm(ctx, user);
    }

    private static PackageInfo info(String pkg, int user) throws Exception {
        try {
            return pm(user).getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.MATCH_DISABLED_COMPONENTS));
        } catch (PackageManager.NameNotFoundException e) {
            return null;
        }
    }

    private static boolean enabled(String pkg, int user) throws Exception {
        PackageInfo pi = info(pkg, user);
        ApplicationInfo ai = pi == null ? null : pi.applicationInfo;
        return ai != null && ai.enabled;
    }

    private static Object call(java.lang.reflect.Method m, Object target, Object... args) throws Exception {
        try {
            return m.invoke(target, args);
        } catch (InvocationTargetException e) {
            if (e.getCause() instanceof Exception) throw (Exception) e.getCause();
            throw e;
        }
    }

    private static Boolean bool(JSONObject p, String key) throws Server.Failure {
        if (!p.has(key)) return null;
        if (!(p.opt(key) instanceof Boolean)) throw new Server.Failure("bad_params", key + " must be true or false");
        return (Boolean) p.opt(key);
    }

    static void require() throws Server.Failure {
        if (!available()) throw new Server.Failure("unsupported", "this image has no microG and no Popcan Store");
    }

    private static boolean inImage(String pkg) {
        String dir = pkg.equals(GMS) ? "GmsCore" : pkg.equals(VENDING) ? "FakeStore" : "PopcanStore";
        return new File("/system/priv-app/" + dir + "/" + dir + ".apk").isFile();
    }

    private static File file() {
        return new File(new File(ctx.getFilesDir(), "services"), "word");
    }

    private static ServicesWord word() {
        File f = file();
        if (!f.exists()) return ServicesWord.OFF;
        try {
            return ServicesWord.parse(new String(Files.readAllBytes(f.toPath()), StandardCharsets.UTF_8));
        } catch (IOException e) {
            Log.w(App.TAG, "services: " + e);
            return ServicesWord.OFF;
        }
    }

    private static void save(ServicesWord w) throws IOException {
        File f = file(), dir = f.getParentFile();
        if (w.equals(word())) return;
        if (!dir.isDirectory() && !dir.mkdirs()) throw new IOException("no services directory");
        File tmp = new File(dir, ".word.tmp");
        try (FileOutputStream out = new FileOutputStream(tmp)) {
            out.write(w.text().getBytes(StandardCharsets.UTF_8));
            out.getFD().sync();
        }
        if (!tmp.renameTo(f)) throw new IOException("can't replace the owner's word");
        try (java.nio.channels.FileChannel d = java.nio.channels.FileChannel.open(dir.toPath())) {
            d.force(true);
        }
    }
}
