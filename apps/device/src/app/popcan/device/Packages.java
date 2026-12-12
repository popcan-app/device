package app.popcan.device;

import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.IntentSender;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageInstaller;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.content.pm.SigningInfo;
import android.content.pm.VersionedPackage;
import android.os.Environment;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.SystemClock;
import android.util.Log;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Comparator;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.regex.Pattern;
import org.json.JSONArray;
import org.json.JSONObject;

final class Packages {
    private static final String STATUS = "app.popcan.device.PACKAGE_STATUS";
    private static final String REQUEST = "app.popcan.device.extra.REQUEST";
    private static final String LEGACY_STATUS = "android.content.pm.extra.LEGACY_STATUS";
    private static final long COMMIT_MINUTES = 15;
    private static final long UNINSTALL_SECONDS = 60;
    private static final long PROGRESS_MS = 500;
    private static final int MAX_MESSAGE = 1024;
    private static final int QUEUE = 8;
    static final Pattern PACKAGE = Pattern.compile("[A-Za-z][A-Za-z0-9_]*(\\.[A-Za-z][A-Za-z0-9_]*)+");

    private static Context ctx;
    private static final ThreadPoolExecutor worker =
            new ThreadPoolExecutor(1, 1, 0, TimeUnit.MILLISECONDS, new ArrayBlockingQueue<>(QUEUE));
    private static final Map<Integer, CompletableFuture<Intent>> waiting = new ConcurrentHashMap<>();
    private static final AtomicInteger requests = new AtomicInteger();

    private static final class Options {
        boolean all;
        boolean replace = true;
        boolean grant = true;
        boolean downgrade;
        boolean system;
    }

    private Packages() {}

    static void start(Context c) {
        ctx = c.getApplicationContext();
        HandlerThread t = new HandlerThread("popcan-packages");
        t.start();
        ctx.registerReceiver(new BroadcastReceiver() {
            @Override
            public void onReceive(Context c, Intent i) {
                CompletableFuture<Intent> f = waiting.get(i.getIntExtra(REQUEST, -1));
                if (f != null) f.complete(i);
            }
        }, new IntentFilter(STATUS), null, new Handler(t.getLooper()), Context.RECEIVER_NOT_EXPORTED);
        Uploads.start(ctx);
    }

    static JSONObject install(JSONObject p) throws Exception {
        String target = p.optString("target", "user");
        if (!target.equals("user") && !target.equals("system")) throw new Server.Failure("bad_params", "target must be user or system");
        Options o = new Options();
        o.system = target.equals("system");
        o.all = all(p);
        o.replace = p.optBoolean("replace", true);
        o.grant = p.optBoolean("grant", true);
        o.downgrade = p.optBoolean("downgrade", false);
        List<Uploads.Upload> ups = Uploads.acquire(ids(p));
        String id = ups.get(0).id;
        try {
            worker.execute(() -> run(id, ups, o));
        } catch (RejectedExecutionException e) {
            Uploads.release(ups, false);
            throw new Server.Failure("busy", "at most " + QUEUE + " installs wait");
        }
        return new JSONObject().put("id", id).put("queued", worker.getQueue().size());
    }

    static JSONObject info(JSONObject p) throws Exception {
        boolean all = all(p);
        List<Uploads.Upload> ups = Uploads.acquire(ids(p));
        try (Bundles.Plan plan = Bundles.inspect(ctx, ups, all)) {
            check(plan, true, false);
            return describe(plan);
        } catch (Bundles.Fail f) {
            throw new Server.Failure(f.code, f.getMessage());
        } finally {
            Uploads.release(ups, false);
        }
    }

    static JSONObject list(JSONObject p) throws Exception {
        boolean thirdParty = p.optBoolean("thirdParty", true);
        PackageManager pm = ctx.getPackageManager();
        List<PackageInfo> all = new ArrayList<>(pm.getInstalledPackages(PackageManager.PackageInfoFlags.of(
                PackageManager.GET_SIGNING_CERTIFICATES | PackageManager.MATCH_DISABLED_COMPONENTS)));
        all.sort(Comparator.comparing((PackageInfo i) -> i.packageName));
        JSONArray out = new JSONArray();
        for (PackageInfo i : all) {
            ApplicationInfo ai = i.applicationInfo;
            boolean system = ai != null && (ai.flags & ApplicationInfo.FLAG_SYSTEM) != 0;
            if (thirdParty && system) continue;
            JSONObject o = new JSONObject().put("package", i.packageName).put("versionCode", i.getLongVersionCode())
                    .put("splits", new JSONArray(i.splitNames == null ? List.of() : Arrays.asList(i.splitNames)))
                    .put("system", system).put("enabled", ai != null && ai.enabled)
                    .put("firstInstall", i.firstInstallTime).put("lastUpdate", i.lastUpdateTime);
            if (i.versionName != null) o.put("versionName", i.versionName);
            String installer = installer(pm, i.packageName);
            if (installer != null) o.put("installer", installer);
            Export.signers(o, i.signingInfo);
            out.put(o);
        }
        return new JSONObject().put("packages", out);
    }

    static JSONObject uninstall(JSONObject p) throws Exception {
        String pkg = p.optString("package", "");
        if (!PACKAGE.matcher(pkg).matches() || pkg.length() > Limits.ID) throw new Server.Failure("bad_params", "package must be a package name");
        if (pkg.equals(ctx.getPackageName())) throw new Server.Failure("bad_params", "the system app can't uninstall itself");
        PackageInfo old = installed(pkg);
        if (old == null) throw new Server.Failure("not_found", "not installed: " + pkg);
        boolean keep = p.optBoolean("keepData", false);
        int flags = keep ? hidden("DELETE_KEEP_DATA") : 0;
        int req = requests.incrementAndGet();
        CompletableFuture<Intent> f = new CompletableFuture<>();
        waiting.put(req, f);
        try {
            PackageInstaller.class.getMethod("uninstall", VersionedPackage.class, int.class, IntentSender.class)
                    .invoke(ctx.getPackageManager().getPackageInstaller(), new VersionedPackage(pkg, PackageManager.VERSION_CODE_HIGHEST), flags, sender(req));
            Intent r = f.get(UNINSTALL_SECONDS, TimeUnit.SECONDS);
            int status = r.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
            if (status != PackageInstaller.STATUS_SUCCESS) throw new Server.Failure(code(status, 0), message(r));
            Network.packagesChanged();
            return new JSONObject().put("package", pkg).put("keptData", keep);
        } catch (TimeoutException e) {
            throw new Server.Failure("timeout", "no answer from the package installer");
        } finally {
            waiting.remove(req);
        }
    }

    private static void run(String id, List<Uploads.Upload> ups, Options o) {
        long start = SystemClock.elapsedRealtime();
        String pkg = null, shared = null;
        boolean drop = false;
        try {
            progress(id, "inspecting", -1, -1);
            try (Bundles.Plan plan = Bundles.inspect(ctx, ups, o.all)) {
                pkg = plan.base.pkg;
                check(plan, o.replace || o.system, o.downgrade);
                if (o.system) SystemPackages.refuse(plan);
                if (!plan.problems.isEmpty()) throw new Bundles.Fail(plan.problems.get(0)[0], plan.problems.get(0)[1]);
                long need = plan.bytes() + plan.obbBytes() + Uploads.RESERVE;
                if (Environment.getDataDirectory().getUsableSpace() < need) throw new Bundles.Fail("storage", "not enough free space for " + need + " bytes");
                if (o.system) {
                    progress(id, "staging", -1, -1);
                    JSONObject staged = SystemPackages.stage(plan, o.grant);
                    JSONObject done = new JSONObject().put("id", id).put("package", pkg).put("format", plan.format).put("target", "system")
                            .put("systemId", staged.getString("id")).put("versionCode", plan.base.versionCode).put("splits", splitNames(plan.chosen))
                            .put("rebootRequired", true).put("ms", SystemClock.elapsedRealtime() - start);
                    if (plan.info.versionName != null) done.put("versionName", plan.info.versionName);
                    drop = true;
                    Server.emit("packages.installed", done);
                    return;
                }
                shared = plan.info.sharedUserId;
                Network.joining(pkg, shared, true);
                Intent r = commit(id, plan, o);
                int status = r.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
                if (status != PackageInstaller.STATUS_SUCCESS) {
                    failed(id, pkg, code(status, r.getIntExtra(LEGACY_STATUS, 0)), message(r), false);
                    return;
                }
                Network.packagesChanged();
                JSONObject done = new JSONObject().put("id", id).put("package", pkg).put("format", plan.format)
                        .put("versionCode", plan.base.versionCode).put("splits", splitNames(plan.chosen));
                if (plan.info.versionName != null) done.put("versionName", plan.info.versionName);
                if (!plan.obb.isEmpty()) {
                    progress(id, "obb", 0, plan.obbBytes());
                    try {
                        writeObb(id, plan, pkg);
                    } catch (IOException e) {
                        failed(id, pkg, "storage", "installed, but the OBB files could not be written: " + e.getMessage(), true);
                        return;
                    }
                    done.put("obb", plan.obb.size());
                }
                drop = true;
                done.put("ms", SystemClock.elapsedRealtime() - start);
                Server.emit("packages.installed", done);
            }
        } catch (Bundles.Fail f) {
            failed(id, pkg, f.code, f.getMessage(), false);
        } catch (Exception e) {
            Log.w(App.TAG, "install " + id, e);
            failed(id, pkg, "internal", String.valueOf(e), false);
        } finally {
            Network.joining(pkg, shared, false);
            Uploads.release(ups, drop);
        }
    }

    private static Intent commit(String id, Bundles.Plan plan, Options o) throws Exception {
        PackageInstaller pi = ctx.getPackageManager().getPackageInstaller();
        PackageInstaller.SessionParams sp = new PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL);
        sp.setAppPackageName(plan.base.pkg);
        sp.setInstallReason(PackageManager.INSTALL_REASON_USER);
        sp.setPackageSource(PackageInstaller.PACKAGE_SOURCE_OTHER);
        sp.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED);
        sp.setSize(plan.bytes());
        int flags = optional("INSTALL_ALLOW_TEST");
        if (o.grant) {
            flags |= optional("INSTALL_ALL_WHITELIST_RESTRICTED_PERMISSIONS");
            for (String perm : runtime(plan.info)) sp.setPermissionState(perm, PackageInstaller.SessionParams.PERMISSION_STATE_GRANTED);
        }
        if (o.downgrade) flags |= hidden("INSTALL_REQUEST_DOWNGRADE");
        java.lang.reflect.Field installFlags = PackageInstaller.SessionParams.class.getField("installFlags");
        installFlags.setInt(sp, installFlags.getInt(sp) | flags);
        int sid = pi.createSession(sp);
        int req = requests.incrementAndGet();
        CompletableFuture<Intent> f = new CompletableFuture<>();
        boolean committed = false;
        try (PackageInstaller.Session s = pi.openSession(sid)) {
            long total = plan.bytes(), written = 0, last = 0;
            byte[] buf = new byte[1 << 20];
            int n = 0;
            for (Bundles.Part part : plan.chosen) {
                try (InputStream in = part.open(); OutputStream out = s.openWrite((n++) + ".apk", 0, part.size)) {
                    for (int r; (r = in.read(buf)) > 0;) {
                        out.write(buf, 0, r);
                        written += r;
                        long now = SystemClock.elapsedRealtime();
                        if (now - last >= PROGRESS_MS) {
                            last = now;
                            s.setStagingProgress(total > 0 ? (float) written / total : 0);
                            progress(id, "writing", written, total);
                        }
                    }
                    s.fsync(out);
                }
            }
            progress(id, "committing", written, total);
            waiting.put(req, f);
            s.commit(sender(req));
            committed = true;
        } finally {
            if (!committed) {
                try {
                    pi.abandonSession(sid);
                } catch (RuntimeException ignored) {
                }
            }
        }
        try {
            Intent r = f.get(COMMIT_MINUTES, TimeUnit.MINUTES);
            if (r.getIntExtra(PackageInstaller.EXTRA_STATUS, 0) == PackageInstaller.STATUS_PENDING_USER_ACTION) {
                try {
                    pi.abandonSession(sid);
                } catch (RuntimeException ignored) {
                }
            }
            return r;
        } catch (TimeoutException e) {
            throw new Bundles.Fail("timeout", "no answer from the package installer");
        } finally {
            waiting.remove(req);
        }
    }

    static List<String> runtime(PackageInfo pi) {
        List<String> out = new ArrayList<>();
        if (pi == null || pi.requestedPermissions == null) return out;
        for (String perm : pi.requestedPermissions) {
            if (runtime(ctx.getPackageManager(), perm)) out.add(perm);
        }
        return out;
    }

    static boolean runtime(PackageManager pm, String perm) {
        try {
            android.content.pm.PermissionInfo info = pm.getPermissionInfo(perm, 0);
            int odd = android.content.pm.PermissionInfo.PROTECTION_FLAG_DEVELOPMENT | android.content.pm.PermissionInfo.PROTECTION_FLAG_APPOP;
            return info.getProtection() == android.content.pm.PermissionInfo.PROTECTION_DANGEROUS && (info.getProtectionFlags() & odd) == 0;
        } catch (PackageManager.NameNotFoundException | RuntimeException e) {
            return false;
        }
    }

    static void grantAll(String pkg) {
        PackageManager pm = ctx.getPackageManager();
        try {
            PackageInfo pi = pm.getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS));
            java.lang.reflect.Method grant = PackageManager.class.getMethod("grantRuntimePermission", String.class, String.class, android.os.UserHandle.class);
            for (String perm : runtime(pi)) {
                try {
                    grant.invoke(pm, pkg, perm, android.os.Process.myUserHandle());
                } catch (ReflectiveOperationException | RuntimeException e) {
                    Log.d(App.TAG, "grant " + perm + ": " + e);
                }
            }
        } catch (PackageManager.NameNotFoundException | ReflectiveOperationException e) {
            Log.w(App.TAG, "grant: " + e);
        }
    }

    private static IntentSender sender(int req) {
        Intent i = new Intent(STATUS).setPackage(ctx.getPackageName()).putExtra(REQUEST, req);
        return PendingIntent.getBroadcast(ctx, req, i, PendingIntent.FLAG_MUTABLE | PendingIntent.FLAG_UPDATE_CURRENT).getIntentSender();
    }

    private static void writeObb(String id, Bundles.Plan plan, String pkg) throws IOException {
        if (!PACKAGE.matcher(pkg).matches()) throw new IOException("package name");
        File dir = new File(Environment.getExternalStorageDirectory(), "Android/obb/" + pkg);
        if (!dir.isDirectory() && !dir.mkdirs()) throw new IOException("can't create Android/obb/" + pkg);
        dir.setReadable(true, false);
        dir.setExecutable(true, false);
        long total = plan.obbBytes(), written = 0, last = 0;
        byte[] buf = new byte[1 << 20];
        for (Bundles.Obb o : plan.obb) {
            File tmp = new File(dir, "." + o.name + ".part");
            File dst = new File(dir, o.name);
            try (InputStream in = o.zip.getInputStream(o.entry); FileOutputStream out = new FileOutputStream(tmp)) {
                for (int r; (r = in.read(buf)) > 0;) {
                    out.write(buf, 0, r);
                    written += r;
                    long now = SystemClock.elapsedRealtime();
                    if (now - last >= PROGRESS_MS) {
                        last = now;
                        progress(id, "obb", written, total);
                    }
                }
                out.getFD().sync();
            } catch (IOException e) {
                tmp.delete();
                throw e;
            }
            if (!tmp.renameTo(dst)) {
                tmp.delete();
                throw new IOException("can't rename " + o.name);
            }
            dst.setReadable(true, false);
        }
        try {
            android.os.storage.StorageManager sm = ctx.getSystemService(android.os.storage.StorageManager.class);
            sm.getClass().getMethod("fixupAppDir", File.class).invoke(sm, dir);
        } catch (ReflectiveOperationException | RuntimeException e) {
            throw new IOException("can't give Android/obb/" + pkg + " to the app: " + e);
        }
    }

    private static void check(Bundles.Plan plan, boolean replace, boolean downgrade) {
        String pkg = plan.base.pkg;
        if (pkg.equals(ctx.getPackageName())) plan.problem("blocked", "the system app can't install itself");
        PackageInfo old = installed(pkg);
        if (old == null) return;
        boolean present = old.applicationInfo != null && (old.applicationInfo.flags & ApplicationInfo.FLAG_INSTALLED) != 0;
        if (present && !replace) plan.problem("conflict", pkg + " is installed and replace is false");
        Boolean match = plan.info == null ? null : signatureMatches(pkg, plan.info.signingInfo);
        if (Boolean.FALSE.equals(match)) plan.problem("signature", "signed with another certificate than the installed " + pkg);
        if (old.getLongVersionCode() > plan.base.versionCode && !downgrade) {
            plan.problem("downgrade", "versionCode " + plan.base.versionCode + " is older than the installed " + old.getLongVersionCode());
        }
    }

    private static Boolean signatureMatches(String pkg, SigningInfo s) {
        if (s == null) return null;
        PackageManager pm = ctx.getPackageManager();
        PackageInfo old = installed(pkg, PackageManager.GET_SIGNING_CERTIFICATES);
        if (old != null && old.applicationInfo != null && (old.applicationInfo.flags & ApplicationInfo.FLAG_INSTALLED) == 0) {
            if (old.signingInfo == null) return null;
            List<Signature> known = Arrays.asList(s.hasMultipleSigners() ? s.getApkContentsSigners() : s.getSigningCertificateHistory());
            for (Signature sig : old.signingInfo.getApkContentsSigners()) {
                if (!known.contains(sig)) return false;
            }
            return true;
        }
        if (s.hasMultipleSigners()) {
            for (Signature sig : s.getApkContentsSigners()) {
                if (!pm.hasSigningCertificate(pkg, sig.toByteArray(), PackageManager.CERT_INPUT_RAW_X509)) return false;
            }
            return true;
        }
        for (Signature sig : s.getSigningCertificateHistory()) {
            if (pm.hasSigningCertificate(pkg, sig.toByteArray(), PackageManager.CERT_INPUT_RAW_X509)) return true;
        }
        return false;
    }

    private static JSONObject describe(Bundles.Plan plan) throws Exception {
        JSONObject o = new JSONObject().put("format", plan.format).put("package", plan.base.pkg).put("versionCode", plan.base.versionCode);
        PackageInfo pi = plan.info;
        if (plan.label != null) o.put("label", plan.label);
        if (pi != null) {
            if (pi.versionName != null) o.put("versionName", pi.versionName);
            if (pi.applicationInfo != null) {
                o.put("minSdk", pi.applicationInfo.minSdkVersion).put("targetSdk", pi.applicationInfo.targetSdkVersion);
            }
            o.put("permissions", new JSONArray(pi.requestedPermissions == null ? List.of() : Arrays.asList(pi.requestedPermissions)));
            Export.signers(o, pi.signingInfo);
        }
        o.put("abis", new JSONArray(plan.abis));
        JSONArray chosen = new JSONArray(), skipped = new JSONArray();
        for (Bundles.Part p : plan.chosen) chosen.put(part(p));
        for (Map.Entry<Bundles.Part, String> e : plan.skipped.entrySet()) skipped.put(part(e.getKey()).put("reason", e.getValue()));
        o.put("splits", new JSONObject().put("chosen", chosen).put("skipped", skipped));
        o.put("bytes", plan.bytes());
        JSONArray obb = new JSONArray();
        for (Bundles.Obb b : plan.obb) obb.put(new JSONObject().put("name", b.name).put("size", b.entry.getSize()));
        o.put("obb", obb);
        PackageInfo old = installed(plan.base.pkg);
        if (old != null) {
            JSONObject in = new JSONObject().put("versionCode", old.getLongVersionCode());
            if (old.versionName != null) in.put("versionName", old.versionName);
            Boolean match = pi == null ? null : signatureMatches(plan.base.pkg, pi.signingInfo);
            if (match != null) in.put("signatureMatch", match);
            o.put("installed", in);
        }
        JSONArray problems = new JSONArray();
        for (String[] pr : plan.problems) problems.put(new JSONObject().put("code", pr[0]).put("message", pr[1]));
        return o.put("problems", problems);
    }

    private static JSONObject part(Bundles.Part p) throws Exception {
        JSONObject o = new JSONObject().put("name", p.name).put("size", p.size);
        if (p.split != null) o.put("split", p.split);
        if (p.feature) o.put("feature", true);
        return o;
    }

    private static JSONArray splitNames(List<Bundles.Part> parts) {
        JSONArray a = new JSONArray();
        for (Bundles.Part p : parts) a.put(p.split == null ? "base" : p.split);
        return a;
    }

    private static List<String> ids(JSONObject p) throws Server.Failure {
        List<String> out = new ArrayList<>();
        if (p.has("uploads")) {
            JSONArray a = Limits.list(p, "uploads");
            for (int i = 0; i < a.length(); i++) {
                String s = a.optString(i, "");
                if (s.isEmpty() || s.length() > Limits.ID) throw new Server.Failure("bad_params", "uploads must hold upload ids");
                out.add(s);
            }
        } else {
            out.add(Limits.id(p, "upload"));
        }
        if (out.isEmpty()) throw new Server.Failure("bad_params", "uploads is empty");
        return out;
    }

    private static boolean all(JSONObject p) throws Server.Failure {
        String s = p.optString("splits", "device");
        if (!s.equals("device") && !s.equals("all")) throw new Server.Failure("bad_params", "splits must be device or all");
        return s.equals("all");
    }

    private static PackageInfo installed(String pkg) {
        return installed(pkg, 0);
    }

    private static PackageInfo installed(String pkg, int flags) {
        try {
            return ctx.getPackageManager().getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.MATCH_UNINSTALLED_PACKAGES | flags));
        } catch (PackageManager.NameNotFoundException e) {
            return null;
        }
    }

    private static String installer(PackageManager pm, String pkg) {
        try {
            return pm.getInstallSourceInfo(pkg).getInstallingPackageName();
        } catch (PackageManager.NameNotFoundException | RuntimeException e) {
            return null;
        }
    }

    private static int hidden(String name) throws ReflectiveOperationException {
        return PackageManager.class.getField(name).getInt(null);
    }

    private static int optional(String name) {
        try {
            return hidden(name);
        } catch (ReflectiveOperationException e) {
            Log.w(App.TAG, "no PackageManager." + name);
            return 0;
        }
    }

    static String code(int status, int legacy) {
        switch (legacy) {
            case -7:
            case -8:
            case -103:
            case -104:
                return "signature";
            case -25:
                return "downgrade";
            case -4:
                return "storage";
            case -12:
            case -16:
            case -29:
            case -113:
                return "incompatible";
            default:
                break;
        }
        switch (status) {
            case PackageInstaller.STATUS_PENDING_USER_ACTION:
            case PackageInstaller.STATUS_FAILURE_BLOCKED:
                return "blocked";
            case PackageInstaller.STATUS_FAILURE_ABORTED:
                return "aborted";
            case PackageInstaller.STATUS_FAILURE_INVALID:
                return "invalid";
            case PackageInstaller.STATUS_FAILURE_CONFLICT:
                return "conflict";
            case PackageInstaller.STATUS_FAILURE_STORAGE:
                return "storage";
            case PackageInstaller.STATUS_FAILURE_INCOMPATIBLE:
                return "incompatible";
            case PackageInstaller.STATUS_FAILURE_TIMEOUT:
                return "timeout";
            default:
                return "failed";
        }
    }

    private static String message(Intent r) {
        String m = r.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE);
        if (m == null) m = "";
        return m.length() > MAX_MESSAGE ? m.substring(0, MAX_MESSAGE) : m;
    }

    private static void progress(String id, String stage, long bytes, long total) {
        try {
            JSONObject o = new JSONObject().put("id", id).put("stage", stage);
            if (bytes >= 0) o.put("bytes", bytes);
            if (total >= 0) o.put("total", total);
            Server.emit("packages.progress", o);
        } catch (Exception ignored) {
        }
    }

    private static void failed(String id, String pkg, String code, String message, boolean installed) {
        try {
            JSONObject o = new JSONObject().put("id", id).put("code", code).put("message", message == null ? "" : message);
            if (pkg != null) o.put("package", pkg);
            if (installed) o.put("installed", true);
            Server.emit("packages.failed", o);
        } catch (Exception ignored) {
        }
    }

    static void delete(File f) {
        File[] children = f.listFiles();
        if (children != null) {
            for (File c : children) delete(c);
        }
        f.delete();
    }
}
