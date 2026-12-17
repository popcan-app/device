package app.popcan.device;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.os.Bundle;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Process;
import android.os.SystemProperties;
import android.os.UserHandle;
import android.util.Log;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.List;
import java.util.TreeSet;
import org.json.JSONArray;
import org.json.JSONObject;

final class Signatures {
    static final String PERMISSION = "android.permission.FAKE_PACKAGE_SIGNATURE";
    static final String META = "fake-signature";

    private static Context ctx;

    private Signatures() {}

    static void start(Context c) {
        ctx = c.getApplicationContext();
        HandlerThread t = new HandlerThread("popcan-signatures");
        t.start();
        Handler work = new Handler(t.getLooper());
        IntentFilter f = new IntentFilter(Intent.ACTION_PACKAGE_ADDED);
        f.addDataScheme("package");
        ctx.registerReceiver(new BroadcastReceiver() {
            @Override
            public void onReceive(Context c, Intent i) {
                if (i.getData() != null) added(i.getData().getSchemeSpecificPart());
            }
        }, f, null, work, Context.RECEIVER_NOT_EXPORTED);
        work.post(Signatures::reconcileAll);
    }

    static synchronized JSONObject state(JSONObject p) throws Exception {
        PackageManager pm = ctx.getPackageManager();
        TreeSet<String> chosen = chosen();
        JSONArray list = new JSONArray();
        TreeSet<String> seen = new TreeSet<>();
        List<PackageInfo> all = pm.getInstalledPackages(PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS | PackageManager.GET_META_DATA));
        all.sort((a, b) -> a.packageName.compareTo(b.packageName));
        for (PackageInfo pi : all) {
            if (Services.managed(pi.packageName)) continue;
            boolean requested = requested(pi), declared = declared(pi);
            if (!requested && !declared && !chosen.contains(pi.packageName)) continue;
            seen.add(pi.packageName);
            list.put(new JSONObject().put("package", pi.packageName).put("requested", requested).put("declared", declared)
                    .put("granted", pm.checkPermission(PERMISSION, pi.packageName) == PackageManager.PERMISSION_GRANTED)
                    .put("chosen", chosen.contains(pi.packageName)));
        }
        for (String pkg : chosen) {
            if (!seen.contains(pkg)) list.put(new JSONObject().put("package", pkg).put("chosen", true).put("installed", false));
        }
        boolean enabled = flag().exists(), active = active();
        return new JSONObject().put("available", Services.jar()).put("enabled", enabled).put("active", active)
                .put("restartRequired", enabled != active).put("packages", list);
    }

    static synchronized JSONObject set(JSONObject p) throws Exception {
        if (!p.has("enabled")) throw new Server.Failure("bad_params", "enabled is required");
        boolean enabled = p.getBoolean("enabled");
        if (!enabled) {
            if (p.has("packages")) throw new Server.Failure("bad_params", "packages only go with enabled:true");
            for (String pkg : chosen()) revoke(pkg);
            save(new TreeSet<>());
            File f = flag();
            if (f.exists() && !f.delete()) throw new IOException("can't remove the flag");
            reconcileAll();
            return changed();
        }
        if (!Services.jar()) throw new Server.Failure("unsupported", "this image has no signature override");
        TreeSet<String> add = new TreeSet<>();
        JSONArray pkgs = p.optJSONArray("packages");
        for (int i = 0; pkgs != null && i < pkgs.length(); i++) {
            String pkg = pkgs.optString(i, "");
            check(pkg);
            add.add(pkg);
        }
        TreeSet<String> chosen = chosen();
        chosen.addAll(add);
        File f = flag();
        if (!f.getParentFile().isDirectory() && !f.getParentFile().mkdirs()) throw new IOException("no signatures directory");
        atomic(f, "on\n");
        save(chosen);
        for (String pkg : add) grant(pkg);
        return changed();
    }

    static synchronized JSONObject grantMethod(JSONObject p) throws Exception {
        String pkg = Limits.id(p, "package");
        if (!flag().exists()) throw new Server.Failure("bad_params", "signature override is off; turn it on with signatures.set");
        check(pkg);
        TreeSet<String> chosen = chosen();
        chosen.add(pkg);
        save(chosen);
        grant(pkg);
        return changed();
    }

    static synchronized JSONObject revokeMethod(JSONObject p) throws Exception {
        String pkg = Limits.id(p, "package");
        TreeSet<String> chosen = chosen();
        boolean had = chosen.remove(pkg);
        boolean granted = ctx.getPackageManager().checkPermission(PERMISSION, pkg) == PackageManager.PERMISSION_GRANTED;
        if (Services.managed(pkg)) throw managed(pkg);
        if (!had && !granted) throw new Server.Failure("not_found", pkg + " has no signature override");
        save(chosen);
        revoke(pkg);
        return changed();
    }

    private static synchronized void added(String pkg) {
        try {
            if (reconcile(pkg, info(pkg), flag().exists(), chosen())) changed();
        } catch (Exception e) {
            Log.w(App.TAG, "signatures: " + e);
        }
    }

    static synchronized void reconcileUser(int userId) {
        if (ctx == null || userId <= 0) return;
        try {
            boolean enabled = flag().exists();
            TreeSet<String> chosen = chosen();
            UserHandle handle = Profiles.of(userId);
            List<?> pkgs = (List<?>) PackageManager.class.getMethod("getInstalledPackagesAsUser", int.class, int.class)
                    .invoke(ctx.getPackageManager(), PackageManager.GET_PERMISSIONS | PackageManager.GET_META_DATA, userId);
            if (pkgs == null) return;
            for (Object item : pkgs) {
                PackageInfo pi = (PackageInfo) item;
                if (pi == null || pi.packageName.equals(ctx.getPackageName()) || Services.managed(pi.packageName) || !requested(pi)) continue;
                boolean want = enabled && chosen.contains(pi.packageName) && declared(pi);
                String method = want ? "grantRuntimePermission" : "revokeRuntimePermission";
                try {
                    PackageManager.class.getMethod(method, String.class, String.class, UserHandle.class)
                            .invoke(ctx.getPackageManager(), pi.packageName, PERMISSION, handle);
                } catch (Exception ignored) {
                }
            }
        } catch (Exception e) {
            Log.w(App.TAG, "signatures user " + userId + ": " + e);
        }
    }

    private static synchronized void reconcileAll() {
        try {
            boolean enabled = flag().exists();
            TreeSet<String> chosen = chosen();
            boolean any = false;
            for (PackageInfo pi : ctx.getPackageManager().getInstalledPackages(PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS | PackageManager.GET_META_DATA))) {
                any |= reconcile(pi.packageName, pi, enabled, chosen);
            }
            if (any) changed();
        } catch (Exception e) {
            Log.w(App.TAG, "signatures: " + e);
        }
    }

    private static boolean reconcile(String pkg, PackageInfo pi, boolean enabled, TreeSet<String> chosen) {
        if (pi == null || pkg.equals(ctx.getPackageName()) || Services.managed(pkg) || !requested(pi)) return false;
        boolean granted = ctx.getPackageManager().checkPermission(PERMISSION, pkg) == PackageManager.PERMISSION_GRANTED;
        boolean want = enabled && chosen.contains(pkg) && declared(pi);
        if (want == granted) return false;
        if (want) grant(pkg);
        else permission("revokeRuntimePermission", pkg);
        return true;
    }

    private static JSONObject changed() throws Exception {
        JSONObject s = state(new JSONObject());
        Server.emit("signatures.changed", s);
        return s;
    }

    private static Server.Failure managed(String pkg) {
        return new Server.Failure("rejected", pkg + " is switched by services.configure");
    }

    private static void check(String pkg) throws Server.Failure {
        if (pkg.isEmpty() || pkg.length() > 255) throw new Server.Failure("bad_params", "packages must be package names");
        if (pkg.equals(ctx.getPackageName())) throw new Server.Failure("bad_params", "not for the system app");
        if (Services.managed(pkg)) throw managed(pkg);
        PackageInfo pi = info(pkg);
        if (pi == null) throw new Server.Failure("not_found", pkg + " is not installed");
        if (!requested(pi)) throw new Server.Failure("bad_params", pkg + " doesn't request " + PERMISSION);
        if (!declared(pi)) throw new Server.Failure("bad_params", pkg + " has no " + META + " meta-data");
    }

    private static PackageInfo info(String pkg) {
        try {
            return ctx.getPackageManager().getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS | PackageManager.GET_META_DATA));
        } catch (PackageManager.NameNotFoundException e) {
            return null;
        }
    }

    private static boolean requested(PackageInfo pi) {
        if (pi.requestedPermissions == null) return false;
        for (String s : pi.requestedPermissions) if (PERMISSION.equals(s)) return true;
        return false;
    }

    private static boolean declared(PackageInfo pi) {
        Bundle meta = pi.applicationInfo == null ? null : pi.applicationInfo.metaData;
        return meta != null && meta.get(META) instanceof String;
    }

    private static void grant(String pkg) {
        permission("grantRuntimePermission", pkg);
    }

    private static void revoke(String pkg) {
        if (info(pkg) == null) return;
        permission("revokeRuntimePermission", pkg);
    }

    private static void permission(String method, String pkg) {
        try {
            PackageManager.class.getMethod(method, String.class, String.class, UserHandle.class)
                    .invoke(ctx.getPackageManager(), pkg, PERMISSION, Process.myUserHandle());
        } catch (ReflectiveOperationException | RuntimeException e) {
            Log.w(App.TAG, "signatures: " + method + " " + pkg + ": " + e);
        }
        for (int u : Profiles.cloneUsers(ctx)) {
            try {
                PackageManager.class.getMethod(method, String.class, String.class, UserHandle.class)
                        .invoke(ctx.getPackageManager(), pkg, PERMISSION, Profiles.of(u));
            } catch (Exception ignored) {
            }
        }
    }

    private static boolean active() {
        return "1".equals(SystemProperties.get("ro.popcan.signatures", ""));
    }

    private static File dir() {
        return new File(ctx.getFilesDir(), "signatures");
    }

    private static File flag() {
        return new File(dir(), "enabled");
    }

    private static TreeSet<String> chosen() {
        TreeSet<String> s = new TreeSet<>();
        File f = new File(dir(), "packages.json");
        if (!f.exists()) return s;
        try {
            JSONArray a = new JSONArray(new String(Files.readAllBytes(f.toPath()), StandardCharsets.UTF_8));
            for (int i = 0; i < a.length(); i++) if (!Services.managed(a.getString(i))) s.add(a.getString(i));
        } catch (Exception e) {
            Log.w(App.TAG, "signatures: " + e);
        }
        return s;
    }

    private static void save(TreeSet<String> pkgs) throws IOException {
        File d = dir();
        if (!d.isDirectory() && !d.mkdirs()) throw new IOException("no signatures directory");
        atomic(new File(d, "packages.json"), new JSONArray(pkgs).toString());
    }

    private static void atomic(File f, String text) throws IOException {
        File tmp = new File(f.getParentFile(), "." + f.getName() + ".tmp");
        try (FileOutputStream out = new FileOutputStream(tmp)) {
            out.write(text.getBytes(StandardCharsets.UTF_8));
            out.getFD().sync();
        }
        if (!tmp.renameTo(f)) throw new IOException("can't replace " + f.getName());
    }
}
