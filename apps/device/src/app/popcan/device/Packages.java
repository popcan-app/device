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
        int user;
        String installer;
        PackageInfo old;
    }

    interface Watch {
        void at(String stage, long bytes, long total) throws Bundles.Fail;

        default void closing() throws Bundles.Fail {}
    }

    private static final Object DEPLOYING = new Object();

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
        for (int user : Profiles.userIds(ctx)) abandon(user);
    }

    private static void abandon(int user) {
        try {
            PackageInstaller pi = Profiles.pm(ctx, user).getPackageInstaller();
            for (PackageInstaller.SessionInfo s : pi.getAllSessions()) {
                if (s.isCommitted() || s.isStaged()) continue;
                try {
                    pi.abandonSession(s.getSessionId());
                } catch (SecurityException ignored) {
                }
            }
        } catch (Exception e) {
            Log.w(App.TAG, "old install sessions: " + e);
        }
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
        Map<String, List<Integer>> disabled = new java.util.HashMap<>();
        Map<String, List<Integer>> holders = p.optBoolean("allUsers", false) ? holders(false, disabled) : null;
        PackageManager pm = ctx.getPackageManager();
        List<PackageInfo> all = new ArrayList<>(pm.getInstalledPackages(PackageManager.PackageInfoFlags.of(
                PackageManager.GET_SIGNING_CERTIFICATES | PackageManager.MATCH_DISABLED_COMPONENTS)));
        if (holders != null) {
            for (Map.Entry<String, List<Integer>> e : holders.entrySet()) {
                PackageInfo i = e.getValue().contains(0) ? null : installed(e.getKey(), e.getValue().get(0));
                if (i != null) all.add(i);
            }
        }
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
            List<Integer> in = holders == null ? List.of(0) : holders.getOrDefault(i.packageName, List.of(0));
            String installer = installer(in.contains(0) ? pm : Profiles.pm(ctx, in.get(0)), i.packageName);
            if (installer != null) o.put("installer", installer);
            if (holders != null) o.put("users", new JSONArray(holders.getOrDefault(i.packageName, List.of())));
            if (disabled.containsKey(i.packageName)) o.put("disabledUsers", new JSONArray(disabled.get(i.packageName)));
            Export.signers(o, i.signingInfo);
            out.put(o);
        }
        return new JSONObject().put("packages", out);
    }

    static JSONObject uninstall(JSONObject p) throws Exception {
        String pkg = p.optString("package", "");
        if (!PACKAGE.matcher(pkg).matches() || pkg.length() > Limits.ID) throw new Server.Failure("bad_params", "package must be a package name");
        if (pkg.equals(ctx.getPackageName())) throw new Server.Failure("bad_params", "the system app can't uninstall itself");
        int user = Apps.user(p);
        if (user != 0 && !Profiles.cloneUsers(ctx).contains(user)) throw new Server.Failure("not_found", "no profile user " + user);
        if ((user == 0 ? leftover(pkg, 0) : installed(pkg, user)) == null) throw new Server.Failure("not_found", "not installed: " + pkg);
        boolean keep = p.optBoolean("keepData", false);
        int flags = keep ? hidden("DELETE_KEEP_DATA") : 0;
        int req = requests.incrementAndGet();
        CompletableFuture<Intent> f = new CompletableFuture<>();
        waiting.put(req, f);
        try {
            PackageInstaller.class.getMethod("uninstall", VersionedPackage.class, int.class, IntentSender.class)
                    .invoke(Profiles.pm(ctx, user).getPackageInstaller(), new VersionedPackage(pkg, PackageManager.VERSION_CODE_HIGHEST), flags, sender(req));
            Intent r = f.get(UNINSTALL_SECONDS, TimeUnit.SECONDS);
            int status = r.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
            if (status != PackageInstaller.STATUS_SUCCESS) throw new Server.Failure(code(status, 0), message(r));
            PermissionPolicy.uninstalled(user, pkg);
            Network.packagesChanged();
            JSONObject out = new JSONObject().put("package", pkg).put("keptData", keep);
            return user == 0 ? out : out.put("user", user);
        } catch (TimeoutException e) {
            throw new Server.Failure("timeout", "no answer from the package installer");
        } finally {
            waiting.remove(req);
        }
    }

    private static void run(String id, List<Uploads.Upload> ups, Options o) {
        long start = SystemClock.elapsedRealtime();
        String pkg = null;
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
                deploy(plan, o, (stage, bytes, total) -> progress(id, stage, bytes, total));
                JSONObject done = new JSONObject().put("id", id).put("package", pkg).put("format", plan.format)
                        .put("versionCode", plan.base.versionCode).put("splits", splitNames(plan.chosen));
                if (plan.info.versionName != null) done.put("versionName", plan.info.versionName);
                if (!plan.obb.isEmpty()) {
                    try {
                        expansions(plan, (stage, bytes, total) -> progress(id, stage, bytes, total));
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
            Uploads.release(ups, drop);
        }
    }

    static void deploy(Bundles.Plan plan, boolean grant, int user, PackageInfo old, Watch w) throws Exception {
        Options o = new Options();
        o.all = true;
        o.grant = grant;
        o.user = user;
        o.installer = Services.VENDING;
        o.old = old;
        deploy(plan, o, w);
    }

    private static void deploy(Bundles.Plan plan, Options o, Watch w) throws Exception {
        String pkg = plan.base.pkg, shared = plan.info.sharedUserId;
        boolean holding = false;
        synchronized (DEPLOYING) {
            Network.joining(pkg, shared, true);
            try {
                List<String> grants = PermissionPolicy.atInstall(plan.info, o.grant, o.user);
                holding = true;
                if (o.user != 0 && o.old != null && o.old.requestedPermissions != null) grants.removeAll(Arrays.asList(o.old.requestedPermissions));
                Intent r = commit(plan, o, grants, w);
                int status = r.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
                if (status != PackageInstaller.STATUS_SUCCESS) throw new Bundles.Fail(code(status, r.getIntExtra(LEGACY_STATUS, 0)), message(r));
                Network.packagesChanged();
                holding = false;
                PermissionPolicy.installed(pkg, grants, o.user);
            } finally {
                if (holding) PermissionPolicy.installFailed(pkg);
                Network.joining(pkg, shared, false);
            }
        }
    }

    private static Intent commit(Bundles.Plan plan, Options o, List<String> grants, Watch w) throws Exception {
        PackageInstaller pi = Profiles.pm(ctx, o.user).getPackageInstaller();
        PackageInstaller.SessionParams sp = new PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL);
        sp.setAppPackageName(plan.base.pkg);
        sp.setInstallReason(PackageManager.INSTALL_REASON_USER);
        sp.setPackageSource(o.installer == null ? PackageInstaller.PACKAGE_SOURCE_OTHER : PackageInstaller.PACKAGE_SOURCE_STORE);
        if (o.installer != null) sp.setInstallerPackageName(o.installer);
        sp.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED);
        sp.setSize(plan.bytes());
        int flags = optional("INSTALL_ALLOW_TEST");
        if (o.grant) {
            flags |= optional("INSTALL_ALL_WHITELIST_RESTRICTED_PERMISSIONS");
            for (String perm : grants) sp.setPermissionState(perm, PackageInstaller.SessionParams.PERMISSION_STATE_GRANTED);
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
                            w.at("writing", written, total);
                        }
                    }
                    s.fsync(out);
                }
            }
            w.at("committing", written, total);
            w.closing();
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

    private static IntentSender sender(int req) {
        Intent i = new Intent(STATUS).setPackage(ctx.getPackageName()).putExtra(REQUEST, req);
        return PendingIntent.getBroadcast(ctx, req, i, PendingIntent.FLAG_MUTABLE | PendingIntent.FLAG_UPDATE_CURRENT).getIntentSender();
    }

    static void expansions(Bundles.Plan plan, Watch w) throws IOException, Bundles.Fail {
        String pkg = plan.base.pkg;
        w.at("obb", 0, plan.obbBytes());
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
            try (InputStream in = o.open(); FileOutputStream out = new FileOutputStream(tmp)) {
                for (int r; (r = in.read(buf)) > 0;) {
                    out.write(buf, 0, r);
                    written += r;
                    long now = SystemClock.elapsedRealtime();
                    if (now - last >= PROGRESS_MS) {
                        last = now;
                        w.at("obb", written, total);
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
        PackageInfo old = known(pkg);
        if (old == null) return;
        if (!replace && installed(pkg, 0) != null) plan.problem("conflict", pkg + " is installed and replace is false");
        Boolean match = plan.info == null ? null : signatureMatches(pkg, plan.info.signingInfo);
        if (Boolean.FALSE.equals(match)) plan.problem("signature", "signed with another certificate than the installed " + pkg);
        if (old.getLongVersionCode() > plan.base.versionCode && !downgrade) {
            plan.problem("downgrade", "versionCode " + plan.base.versionCode + " is older than the installed " + old.getLongVersionCode());
        }
    }

    private static Boolean signatureMatches(String pkg, SigningInfo s) {
        if (s == null) return null;
        PackageManager pm = ctx.getPackageManager();
        PackageInfo here = leftover(pkg, PackageManager.GET_SIGNING_CERTIFICATES);
        PackageInfo old = here != null ? here : known(pkg);
        if (old != null && (here == null || old.applicationInfo != null && (old.applicationInfo.flags & ApplicationInfo.FLAG_INSTALLED) == 0)) {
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
        for (Bundles.Obb b : plan.obb) obb.put(new JSONObject().put("name", b.name).put("size", b.size()));
        o.put("obb", obb);
        PackageInfo old = known(plan.base.pkg);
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

    static JSONArray splitNames(List<Bundles.Part> parts) {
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

    static Map<String, List<Integer>> holders(boolean thirdParty) throws Exception {
        return holders(thirdParty, new java.util.HashMap<>());
    }

    private static Map<String, List<Integer>> holders(boolean thirdParty, Map<String, List<Integer>> disabled) throws Exception {
        Map<String, List<Integer>> out = new java.util.TreeMap<>();
        for (int user : Profiles.userIds(ctx)) {
            for (PackageInfo i : Profiles.pm(ctx, user).getInstalledPackages(PackageManager.PackageInfoFlags.of(PackageManager.MATCH_DISABLED_COMPONENTS))) {
                if (thirdParty && i.applicationInfo != null && (i.applicationInfo.flags & ApplicationInfo.FLAG_SYSTEM) != 0) continue;
                out.computeIfAbsent(i.packageName, k -> new ArrayList<>()).add(user);
                if (i.applicationInfo != null && !i.applicationInfo.enabled) disabled.computeIfAbsent(i.packageName, k -> new ArrayList<>()).add(user);
            }
        }
        for (List<Integer> users : out.values()) users.sort(null);
        for (List<Integer> users : disabled.values()) users.sort(null);
        return out;
    }

    static List<Integer> users(String pkg) {
        List<Integer> out = new ArrayList<>();
        for (int user : Profiles.userIds(ctx)) if (installed(pkg, user) != null) out.add(user);
        out.sort(null);
        return out;
    }

    static PackageInfo installed(String pkg, int user) {
        try {
            return Profiles.pm(ctx, user).getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(
                    PackageManager.GET_SIGNING_CERTIFICATES | PackageManager.GET_PERMISSIONS | PackageManager.MATCH_DISABLED_COMPONENTS));
        } catch (Exception e) {
            return null;
        }
    }

    static PackageInfo known(String pkg) {
        for (int user : Profiles.userIds(ctx)) {
            PackageInfo pi = installed(pkg, user);
            if (pi != null) return pi;
        }
        return leftover(pkg, PackageManager.GET_SIGNING_CERTIFICATES);
    }

    static StoreSigners signers(SigningInfo s) {
        List<String> current = new ArrayList<>(), lineage = new ArrayList<>();
        if (s != null) {
            if (s.getApkContentsSigners() != null) for (Signature sig : s.getApkContentsSigners()) current.add(Export.sha256(sig));
            if (!s.hasMultipleSigners() && s.hasPastSigningCertificates()) for (Signature sig : s.getSigningCertificateHistory()) lineage.add(Export.sha256(sig));
        }
        return new StoreSigners(current, lineage);
    }

    private static PackageInfo leftover(String pkg, int flags) {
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
