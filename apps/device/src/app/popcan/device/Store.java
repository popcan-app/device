package app.popcan.device;

import android.app.ActivityOptions;
import android.app.PendingIntent;
import android.content.Context;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.os.Process;
import android.os.SystemClock;
import android.system.Os;
import android.system.OsConstants;
import android.util.Log;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.security.DigestInputStream;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;
import java.util.UUID;
import java.util.concurrent.Semaphore;
import java.util.regex.Pattern;
import org.json.JSONArray;
import org.json.JSONObject;

final class Store {
    private static final int LOOKUPS = 3;
    private static final int BATCH = 50;
    private static final int MAX_UPDATES = 500;
    private static final int MAX_QUERY = 200;
    private static final int MAX_SIGNERS = 16;
    private static final long PAGE_VERSION = 2;
    private static final long UPDATES_MS = 120_000;
    private static final long POLL_MS = 500;
    private static final long STALL_MS = 5 * 60 * 1000;
    private static final String OFF = "Popcan Store was switched off";
    private static final Pattern ID = Pattern.compile("[A-Za-z0-9._-]{1,64}");

    private static final StoreJobs jobs = new StoreJobs();
    private static final Semaphore lookups = new Semaphore(LOOKUPS);
    private static volatile StoreJobs.Job current;
    private static volatile Set<String> methods;
    private static volatile long methodsOf;
    private static Context ctx;
    private static File dir;

    private Store() {}

    static void start(Context c) {
        ctx = c.getApplicationContext();
        dir = new File(ctx.createDeviceProtectedStorageContext().getFilesDir(), "store");
        Packages.delete(dir);
        StoreClient.start(ctx, () -> current != null);
        Thread t = new Thread(Store::work, "popcan-store");
        t.setDaemon(true);
        t.start();
    }

    static void features(JSONArray f) {
        f.put("store");
        PackageInfo store = Packages.installed(Services.STORE, 0);
        if (store != null && store.getLongVersionCode() >= PAGE_VERSION) f.put("storePage");
    }

    static void off() {
        for (StoreJobs.Job j : jobs.cancelAll("rejected")) failed(j, "rejected", OFF, null);
        StoreClient.drop();
    }

    private static void require() throws Server.Failure {
        Services.require();
        if (!Services.store()) throw new Server.Failure("rejected", "Popcan Store is off; turn it on with services.configure");
    }

    private interface Lookup<T> {
        T run() throws Exception;
    }

    private static <T> T lookup(Lookup<T> l) throws Exception {
        require();
        if (!lookups.tryAcquire()) throw new Server.Failure("busy", "at most " + LOOKUPS + " store lookups at once");
        try {
            return l.run();
        } catch (StoreJson.Bad e) {
            throw new Server.Failure("internal", "the store's answer: " + e.getMessage());
        } finally {
            lookups.release();
        }
    }

    static JSONObject authStatus(JSONObject p) throws Exception {
        require();
        try {
            return new JSONObject(StoreReply.status(StoreClient.call("auth.status", new JSONObject()).result));
        } catch (StoreJson.Bad e) {
            throw new Server.Failure("internal", "the store's answer: " + e.getMessage());
        }
    }

    static JSONObject authSelect(JSONObject p) throws Exception {
        require();
        Object mode = p.opt("mode");
        if (!(mode instanceof String) || !StoreReply.MODES.contains(mode)) throw new Server.Failure("bad_params", "mode must be none, anonymous, microg or manual");
        boolean named = mode.equals("microg") || mode.equals("manual");
        JSONObject ask = new JSONObject().put("mode", mode);
        if (p.has("account")) {
            if (!named) throw new Server.Failure("bad_params", "account is for microg and manual");
            ask.put("account", Limits.id(p, "account"));
        }
        if (p.has("signIn")) {
            if (!(p.opt("signIn") instanceof Boolean) || !mode.equals("manual")) throw new Server.Failure("bad_params", "signIn is true or false, for manual only");
            ask.put("signIn", p.getBoolean("signIn"));
        }
        int display = 0;
        if (p.has("display")) {
            if (!(p.opt("display") instanceof Integer)) throw new Server.Failure("bad_params", "display must be a number");
            display = p.getInt("display");
        }
        if (named && !Displays.exists(ctx, display)) throw new Server.Failure("not_found", "no display " + display);
        if (mode.equals("microg") && !Services.microg()) throw new Server.Failure("rejected", "microG is off; turn it on with services.configure");
        if (mode.equals("none")) return select(ask, display);
        int at = display;
        return lookup(() -> select(ask, at));
    }

    private static JSONObject select(JSONObject ask, int display) throws Exception {
        StoreClient.Reply r = StoreClient.call("auth.select", ask);
        r.close();
        try {
            String action = StoreReply.action(r.result);
            JSONObject out = new JSONObject().put("status", new JSONObject(StoreReply.status(StoreReply.map(r.result.get("status")))));
            if (action == null) return out;
            show(r.screen, display);
            StoreClient.keep(StoreClient.SIGN_IN_MS);
            return out.put("action", action).put("display", display);
        } catch (StoreJson.Bad e) {
            throw new Server.Failure("internal", "the store's answer: " + e.getMessage());
        }
    }

    private static void show(PendingIntent screen, int display) throws Exception {
        Set<String> makers = Set.of(Services.STORE, Services.GMS);
        if (screen == null || !screen.isActivity() || !makers.contains(String.valueOf(screen.getCreatorPackage()))
                || screen.getCreatorUid() != Apps.packageUid(ctx, screen.getCreatorPackage(), 0)) {
            throw new Server.Failure("internal", "the store gave no screen of its own or of microG");
        }
        Browser.sawApp(screen.getCreatorPackage(), display);
        Hwc.boost(display);
        ActivityOptions o = ActivityOptions.makeBasic().setLaunchDisplayId(display)
                .setPendingIntentBackgroundActivityStartMode(ActivityOptions.MODE_BACKGROUND_ACTIVITY_START_ALLOW_ALWAYS);
        try {
            screen.send(ctx, 0, null, null, null, null, o.toBundle());
        } catch (PendingIntent.CanceledException e) {
            throw new Server.Failure("aborted", "the store took its screen back");
        }
    }

    static JSONObject search(JSONObject p) throws Exception {
        require();
        Object query = p.opt("query");
        if (!(query instanceof String) || ((String) query).isBlank() || ((String) query).length() > MAX_QUERY
                || ((String) query).chars().anyMatch(Character::isISOControl)) {
            throw new Server.Failure("bad_params", "query must be 1 to " + MAX_QUERY + " characters");
        }
        JSONObject ask = new JSONObject().put("query", query);
        page(p, ask);
        return lookup(() -> new JSONObject(StoreReply.search(StoreClient.call("search", ask).result)));
    }

    private static void page(JSONObject p, JSONObject ask) throws Exception {
        if (!p.has("page")) return;
        Object page = p.opt("page");
        if (!(page instanceof String) || ((String) page).isEmpty() || ((String) page).length() > StoreReply.MAX_PAGE) {
            throw new Server.Failure("bad_params", "page must be the next of an earlier answer");
        }
        ask.put("page", page);
    }

    static JSONObject reviews(JSONObject p) throws Exception {
        require();
        Object pkg = p.opt("package"), sort = p.has("sort") ? p.opt("sort") : "helpful";
        if (!(pkg instanceof String) || !StoreReply.isPackage((String) pkg)) throw new Server.Failure("bad_params", "package must be a package name");
        if (!"helpful".equals(sort) && !"newest".equals(sort)) throw new Server.Failure("bad_params", "sort must be helpful or newest");
        JSONObject ask = new JSONObject().put("package", pkg).put("sort", sort);
        page(p, ask);
        return lookup(() -> {
            if (!knows("reviews")) throw new Server.Failure("unsupported", "this Popcan Store gives no reviews");
            return new JSONObject(StoreReply.reviews(StoreClient.call("reviews", ask).result)).put("package", pkg);
        });
    }

    private static boolean knows(String method) throws Exception {
        PackageInfo store = Packages.installed(Services.STORE, 0);
        long version = store == null ? 0 : store.getLongVersionCode();
        Set<String> known = methods;
        if (known == null || methodsOf != version) {
            known = StoreReply.methods(StoreClient.call("hello", new JSONObject()).result);
            methods = known;
            methodsOf = version;
        }
        return known.contains(method);
    }

    static JSONObject details(JSONObject p) throws Exception {
        require();
        List<String> pkgs = packages(p, BATCH);
        return lookup(() -> new JSONObject(ask(pkgs)));
    }

    private static Map<String, Object> ask(List<String> pkgs) throws Exception {
        return StoreReply.details(StoreClient.call("details", new JSONObject().put("packages", new JSONArray(pkgs))).result, pkgs);
    }

    private static List<String> packages(JSONObject p, int max) throws Server.Failure {
        JSONArray a = p.optJSONArray("packages");
        if (a == null || a.length() == 0 || a.length() > max) throw new Server.Failure("bad_params", "packages must be 1 to " + max + " package names");
        Set<String> out = new LinkedHashSet<>();
        for (int i = 0; i < a.length(); i++) {
            Object s = a.opt(i);
            if (!(s instanceof String) || !StoreReply.isPackage((String) s)) throw new Server.Failure("bad_params", "packages must be package names");
            out.add((String) s);
        }
        return new ArrayList<>(out);
    }

    static JSONObject updates(JSONObject p) throws Exception {
        require();
        List<String> only = p.has("packages") ? packages(p, MAX_UPDATES) : null;
        return lookup(() -> {
            TreeMap<String, List<Integer>> have = new TreeMap<>(Packages.holders(true));
            have.keySet().removeIf(pkg -> refused(pkg) || only != null && !only.contains(pkg) || !StoreReply.isPackage(pkg));
            List<String> names = new ArrayList<>(have.keySet());
            boolean truncated = names.size() > MAX_UPDATES;
            if (truncated) names = names.subList(0, MAX_UPDATES);
            JSONArray updates = new JSONArray(), missing = new JSONArray();
            long end = SystemClock.elapsedRealtime() + UPDATES_MS;
            for (int i = 0; i < names.size(); i += BATCH) {
                if (SystemClock.elapsedRealtime() > end) throw new Server.Failure("timeout", "Play answers too slowly");
                Map<String, Object> r = ask(names.subList(i, Math.min(names.size(), i + BATCH)));
                for (Object pkg : (List<?>) r.get("missing")) missing.put(pkg);
                for (Object o : (List<?>) r.get("apps")) {
                    JSONObject u = update(StoreReply.map(o), have);
                    if (u != null) updates.put(u);
                }
            }
            return new JSONObject().put("updates", updates).put("missing", missing).put("checked", names.size()).put("truncated", truncated);
        });
    }

    private static JSONObject update(Map<String, Object> app, Map<String, List<Integer>> have) throws Exception {
        String pkg = (String) app.get("package");
        List<Integer> users = have.get(pkg);
        PackageInfo now = Packages.installed(pkg, users.get(0));
        long code = (Long) app.get("versionCode");
        if (now == null || code <= now.getLongVersionCode() || !Boolean.TRUE.equals(app.get("available"))) return null;
        JSONObject out = new JSONObject();
        for (String key : new String[] {"package", "name", "icon", "versionCode", "versionName", "size", "updated", "free", "certSha256"}) {
            out.put(key, JSONObject.wrap(app.get(key)));
        }
        JSONObject installed = new JSONObject().put("versionCode", now.getLongVersionCode());
        if (now.versionName != null) installed.put("versionName", now.versionName);
        return out.put("installed", installed).put("users", new JSONArray(users))
                .put("signerMatch", Packages.signers(now.signingInfo).known(certs(app)));
    }

    private static List<String> certs(Map<String, Object> app) {
        List<String> out = new ArrayList<>();
        for (Object c : (List<?>) app.get("certSha256")) out.add((String) c);
        return out;
    }

    private static boolean refused(String pkg) {
        return Services.managed(pkg) || pkg.equals(ctx.getPackageName());
    }

    static JSONObject install(JSONObject p) throws Exception {
        require();
        Object pkg = p.opt("package"), code = p.opt("versionCode");
        if (!(pkg instanceof String) || !StoreReply.isPackage((String) pkg)) throw new Server.Failure("bad_params", "package must be a package name");
        if (!(code instanceof Integer || code instanceof Long) || ((Number) code).longValue() < 1) throw new Server.Failure("bad_params", "versionCode must be the number store.details gave");
        if (p.has("grant") && !(p.opt("grant") instanceof Boolean)) throw new Server.Failure("bad_params", "grant must be true or false");
        String id = UUID.randomUUID().toString();
        if (p.has("id")) {
            if (!(p.opt("id") instanceof String) || !ID.matcher(p.getString("id")).matches()) throw new Server.Failure("bad_params", "id must match [A-Za-z0-9._-]{1,64}");
            id = p.getString("id");
        }
        Set<String> expected = signers(p);
        if (refused((String) pkg)) throw new Server.Failure("blocked", pkg + " is part of the image");
        StoreJobs.Job j = new StoreJobs.Job(id, (String) pkg, ((Number) code).longValue(), users(p, (String) pkg), expected, p.optBoolean("grant", true));
        int queued;
        try {
            queued = jobs.add(j);
        } catch (StoreJobs.Full e) {
            throw new Server.Failure("busy", e.getMessage());
        }
        if (!Services.store() && jobs.cancel(id, "rejected") == StoreJobs.Cancel.WAITED) {
            throw new Server.Failure("rejected", "Popcan Store is off");
        }
        return new JSONObject().put("id", id).put("queued", queued);
    }

    private static List<Integer> users(JSONObject p, String pkg) throws Server.Failure {
        if (!p.has("users")) {
            List<Integer> now = Packages.users(pkg);
            if (now.isEmpty()) throw new Server.Failure("bad_params", "users is required for an app nobody has");
            return now;
        }
        JSONArray a = p.optJSONArray("users");
        if (a == null || a.length() == 0 || a.length() > Apps.MAX_USER) throw new Server.Failure("bad_params", "users must list Android users");
        Set<Integer> out = new TreeSet<>(), known = new HashSet<>(Profiles.cloneUsers(ctx));
        known.add(0);
        for (int i = 0; i < a.length(); i++) {
            if (!(a.opt(i) instanceof Integer)) throw new Server.Failure("bad_params", "users must list Android users");
            int u = a.optInt(i);
            if (!known.contains(u)) throw new Server.Failure("not_found", "no profile user " + u);
            out.add(u);
        }
        return new ArrayList<>(out);
    }

    private static Set<String> signers(JSONObject p) throws Server.Failure {
        if (!p.has("expectedSigners")) return null;
        JSONArray a = p.optJSONArray("expectedSigners");
        if (a == null || a.length() == 0 || a.length() > MAX_SIGNERS) throw new Server.Failure("bad_params", "expectedSigners must be 1 to " + MAX_SIGNERS + " SHA-256 digests");
        Set<String> out = new LinkedHashSet<>();
        for (int i = 0; i < a.length(); i++) {
            Object s = a.opt(i);
            if (!(s instanceof String) || !StoreReply.isHex((String) s, 64)) throw new Server.Failure("bad_params", "expectedSigners must be SHA-256 digests in lower-case hex");
            out.add((String) s);
        }
        return out;
    }

    static JSONObject cancel(JSONObject p) throws Exception {
        require();
        String id = Limits.id(p, "id");
        switch (jobs.cancel(id, "cancelled")) {
            case UNKNOWN:
                throw new Server.Failure("not_found", "no such install under way");
            case LATE:
                throw new Server.Failure("rejected", "Android is already installing it");
            case WAITED:
                for (StoreJobs.Job j : jobs.list(x -> x)) if (j.id.equals(id)) failed(j, "cancelled", "cancelled", null);
                break;
            default:
                break;
        }
        return new JSONObject().put("id", id);
    }

    static JSONObject installs(JSONObject p) throws Exception {
        require();
        return new JSONObject().put("installs", new JSONArray(jobs.list(Store::describe)));
    }

    private static JSONObject describe(StoreJobs.Job j) {
        try {
            JSONObject o = new JSONObject().put("id", j.id).put("package", j.pkg).put("versionCode", j.versionCode)
                    .put("users", new JSONArray(j.users)).put("stage", j.stage);
            if (j.bytes >= 0) o.put("bytes", j.bytes);
            if (j.total >= 0) o.put("total", j.total);
            if (j.code != null) o.put("code", j.code);
            return o;
        } catch (org.json.JSONException e) {
            return new JSONObject();
        }
    }

    private static void work() {
        while (true) {
            try {
                StoreJobs.Job j = jobs.take();
                current = j;
                run(j);
            } catch (InterruptedException e) {
                return;
            } catch (RuntimeException e) {
                Log.w(App.TAG, "store: " + e);
            } finally {
                current = null;
            }
        }
    }

    private static final class Work {
        final long start = SystemClock.elapsedRealtime();
        File staging;
        String download;
        boolean installed;
    }

    private static void run(StoreJobs.Job j) {
        Work w = new Work();
        String code = "internal", message = "";
        JSONObject done = null;
        try {
            done = install(j, w);
            code = null;
        } catch (Bundles.Fail e) {
            code = e.code;
            message = e.getMessage();
        } catch (Server.Failure e) {
            code = e.code;
            message = e.getMessage();
        } catch (StoreJson.Bad e) {
            message = "the store's answer: " + e.getMessage();
        } catch (Exception | OutOfMemoryError | StackOverflowError e) {
            Log.w(App.TAG, "store install " + j.id, e);
            message = String.valueOf(e);
        } finally {
            clean(w);
        }
        String stopped = jobs.stopped(j);
        if (code != null && stopped != null) {
            code = stopped;
            message = stopped.equals("cancelled") ? "cancelled" : OFF;
        }
        jobs.finish(j, code);
        if (code != null) failed(j, code, message, w.installed ? Packages.users(j.pkg) : null);
        else Server.emit("store.installed", done);
    }

    private static void clean(Work w) {
        release(w);
        if (w.staging != null) Packages.delete(w.staging);
        w.staging = null;
    }

    private static void release(Work w) {
        if (w.download == null) return;
        String id = w.download;
        w.download = null;
        if (!Services.store()) return;
        try {
            StoreClient.call("download.release", new JSONObject().put("download", id)).close();
        } catch (Exception e) {
            Log.d(App.TAG, "store release: " + e.getMessage());
        }
    }

    private static JSONObject install(StoreJobs.Job j, Work w) throws Exception {
        at(j, "resolving", -1, -1);
        Map<String, Object> app = offered(j);
        List<String> play = certs(app);
        PackageInfo old = Packages.known(j.pkg);
        List<Integer> before = Packages.users(j.pkg);
        if (old != null && old.getLongVersionCode() > j.versionCode) {
            throw new Bundles.Fail("downgrade", "the phone has " + old.getLongVersionCode() + ", newer than " + j.versionCode);
        }
        JSONObject out = new JSONObject().put("id", j.id).put("package", j.pkg).put("versionCode", j.versionCode);
        if (old != null && !before.isEmpty() && old.getLongVersionCode() == j.versionCode) {
            trusted(Packages.signers(old.signingInfo), play, j.expected);
            if (!jobs.close(j)) throw new Bundles.Fail("cancelled", "cancelled");
            w.installed = true;
            link(j, before, before);
            return finished(j, w, out);
        }
        if (old != null && !before.isEmpty()) out.put("previous", old.getLongVersionCode());
        List<Staged> copied = fetch(j, w, old);
        at(j, "inspecting", -1, -1);
        List<Uploads.Upload> apks = new ArrayList<>();
        List<Bundles.Obb> obb = new ArrayList<>();
        for (Staged s : copied) {
            if (s.from.kind.equals("obb")) obb.add(new Bundles.Obb(s.from.name, s.file));
            else apks.add(new Uploads.Upload(s.file.getName(), "", s.file.length(), s.file));
        }
        try (Bundles.Plan plan = Bundles.inspect(ctx, apks, true)) {
            if (!plan.format.equals("apk") && !plan.format.equals("splits")) throw new Bundles.Fail("invalid", "the download is a bundle, not an APK");
            if (plan.base.file != apks.get(0).file) throw new Bundles.Fail("invalid", "the base APK is another file than the store said");
            if (!plan.base.pkg.equals(j.pkg) || plan.base.versionCode != j.versionCode) throw new Bundles.Fail("invalid", "the APK is another app or version than asked for");
            if (!plan.problems.isEmpty()) throw new Bundles.Fail(plan.problems.get(0)[0], plan.problems.get(0)[1]);
            plan.obb.addAll(obb);
            StoreSigners signers = Packages.signers(plan.info.signingInfo);
            old = Packages.known(j.pkg);
            before = Packages.users(j.pkg);
            if (old == null) {
                trusted(signers, play, j.expected);
            } else {
                if (old.getLongVersionCode() > j.versionCode) throw new Bundles.Fail("downgrade", "the phone has a newer version");
                if (!signers.replaces(Packages.signers(old.signingInfo))) throw new Bundles.Fail("signature", "signed with another certificate than the installed " + j.pkg);
                if (j.expected != null && !signers.known(j.expected)) throw new Bundles.Fail("signature", "not signed by an expected certificate");
            }
            Set<Integer> wanted = new TreeSet<>(before);
            wanted.addAll(j.users);
            Packages.deploy(plan, j.grant, wanted.iterator().next(), old, new Packages.Watch() {
                @Override
                public void at(String stage, long bytes, long total) throws Bundles.Fail {
                    Store.at(j, stage, bytes, total);
                }

                @Override
                public void closing() throws Bundles.Fail {
                    if (!jobs.close(j)) throw new Bundles.Fail("cancelled", "cancelled");
                }
            });
            w.installed = true;
            link(j, before, Packages.users(j.pkg));
            if (!plan.obb.isEmpty()) {
                try {
                    Packages.expansions(plan, (stage, bytes, total) -> at(j, stage, bytes, total));
                } catch (IOException e) {
                    throw new Bundles.Fail("storage", "installed, but the OBB files could not be written: " + e.getMessage());
                }
                out.put("obb", plan.obb.size());
            }
            out.put("splits", Packages.splitNames(plan.chosen));
        }
        return finished(j, w, out);
    }

    private static JSONObject finished(StoreJobs.Job j, Work w, JSONObject out) throws Exception {
        PackageInfo now = Packages.known(j.pkg);
        if (now != null && now.versionName != null) out.put("versionName", now.versionName);
        return out.put("users", new JSONArray(Packages.users(j.pkg))).put("ms", SystemClock.elapsedRealtime() - w.start);
    }

    private static final class Staged {
        final StoreReply.File from;
        final File file;

        Staged(StoreReply.File from, File file) {
            this.from = from;
            this.file = file;
        }
    }

    private static StoreReply.Download transfer(String method, JSONObject ask, StoreJobs.Job j) throws Exception {
        return StoreReply.download(StoreClient.call(method, ask).result, j.pkg, j.versionCode);
    }

    private static List<Staged> fetch(StoreJobs.Job j, Work w, PackageInfo old) throws Exception {
        JSONObject ask = new JSONObject().put("package", j.pkg).put("versionCode", j.versionCode);
        if (old != null && old.signingInfo != null && old.signingInfo.getApkContentsSigners() != null) {
            ask.put("installedCertSha1", Uploads.hex(MessageDigest.getInstance("SHA-1").digest(old.signingInfo.getApkContentsSigners()[0].toByteArray())));
        }
        StoreReply.Download d = transfer("download", ask, j);
        w.download = d.id;
        JSONObject ref = new JSONObject().put("download", d.id);
        long moved = SystemClock.elapsedRealtime(), seen = -1;
        boolean measured = false;
        while (d.running() || d.state.equals("ready") && d.files.isEmpty()) {
            at(j, "downloading", d.received, d.total);
            if (d.total > 0 && !measured) {
                room(Math.max(0, d.total - d.received) + d.total);
                measured = true;
            }
            portable(d, j);
            long now = SystemClock.elapsedRealtime();
            if (d.received != seen) {
                seen = d.received;
                moved = now;
            } else if (now - moved > STALL_MS) {
                throw new Bundles.Fail("timeout", "the download stands still");
            }
            SystemClock.sleep(POLL_MS);
            d = transfer("download.status", ref, j);
            if (!d.id.equals(w.download)) throw new StoreJson.Bad("another download");
        }
        if (d.state.equals("failed")) throw new Bundles.Fail(d.error, "the download failed");
        if (!d.state.equals("ready")) throw new Bundles.Fail("aborted", "the store gave the download up");
        portable(d, j);
        long total = 0, written = 0;
        for (StoreReply.File f : d.files) total += f.size;
        room(total);
        w.staging = new File(dir, UUID.randomUUID().toString());
        if (!w.staging.mkdirs()) throw new IOException("no staging directory");
        List<Staged> out = new ArrayList<>();
        for (StoreReply.File f : d.files) {
            File to = new File(w.staging, f.index + (f.kind.equals("obb") ? ".obb" : ".apk"));
            copy(j, d.id, f, to, written, total);
            written += f.size;
            out.add(new Staged(f, to));
        }
        release(w);
        return out;
    }

    private static void portable(StoreReply.Download d, StoreJobs.Job j) throws Bundles.Fail {
        boolean obb = false;
        for (StoreReply.File f : d.files) obb |= f.kind.equals("obb");
        if (!obb) return;
        Set<Integer> users = new TreeSet<>(Packages.users(j.pkg));
        users.addAll(j.users);
        if (!users.equals(Set.of(0))) throw new Bundles.Fail("unsupported", "an app with OBB files can only be installed for the main user");
    }

    private static void room(long bytes) throws Bundles.Fail {
        if (dir.getParentFile().getUsableSpace() < bytes + Uploads.RESERVE) throw new Bundles.Fail("storage", "not enough free space for " + bytes + " bytes");
    }

    private static void copy(StoreJobs.Job j, String download, StoreReply.File f, File to, long before, long total) throws Exception {
        StoreClient.Reply r = StoreClient.call("download.open", new JSONObject().put("download", download).put("file", f.index));
        try {
            if (r.file == null) throw new StoreJson.Bad("no file");
            android.system.StructStat st = Os.fstat(r.file.getFileDescriptor());
            if (!OsConstants.S_ISREG(st.st_mode) || st.st_size != f.size) throw new Bundles.Fail("integrity", "a file of another size than announced");
            MessageDigest sha = MessageDigest.getInstance(f.sha256 != null ? "SHA-256" : "SHA-1");
            long left = f.size, last = 0;
            byte[] buf = new byte[1 << 20];
            try (DigestInputStream in = new DigestInputStream(new FileInputStream(r.file.getFileDescriptor()), sha); FileOutputStream out = new FileOutputStream(to)) {
                while (left > 0) {
                    int n = in.read(buf, 0, (int) Math.min(buf.length, left));
                    if (n < 0) throw new Bundles.Fail("integrity", "a file is cut short");
                    out.write(buf, 0, n);
                    left -= n;
                    long now = SystemClock.elapsedRealtime();
                    if (now - last >= POLL_MS) {
                        last = now;
                        at(j, "copying", before + f.size - left, total);
                    }
                }
            }
            if (!Uploads.hex(sha.digest()).equals(f.sha256 != null ? f.sha256 : f.sha1)) throw new Bundles.Fail("integrity", "a file with another hash than announced");
        } finally {
            r.close();
        }
    }

    private static void trusted(StoreSigners signers, List<String> play, Set<String> expected) throws Bundles.Fail {
        if (!signers.known(play)) throw new Bundles.Fail("signature", "not signed by a certificate Play names");
        if (expected != null && !signers.known(expected)) throw new Bundles.Fail("signature", "not signed by an expected certificate");
    }

    private static Map<String, Object> offered(StoreJobs.Job j) throws Exception {
        List<String> one = List.of(j.pkg);
        JSONObject ask = new JSONObject().put("packages", new JSONArray(one));
        Map<String, Object> answer = StoreClient.call("details", ask, () -> jobs.stopped(j) != null).result;
        List<?> apps = (List<?>) StoreReply.details(answer, one).get("apps");
        if (apps.isEmpty()) throw new Bundles.Fail("not_found", "Play does not show " + j.pkg + " to this phone");
        Map<String, Object> app = StoreReply.map(apps.get(0));
        if (!Boolean.TRUE.equals(app.get("available"))) throw new Bundles.Fail("not_supported", "Play does not offer it to this phone: " + app.get("restriction"));
        if ((Long) app.get("versionCode") != j.versionCode) {
            throw new Bundles.Fail("outdated", "Play offers version " + app.get("versionCode") + " now");
        }
        return app;
    }

    private static void link(StoreJobs.Job j, List<Integer> before, List<Integer> now) throws Exception {
        at(j, "linking", -1, -1);
        for (int user : j.users) {
            if (now.contains(user)) continue;
            if (user == 0) linkMain(j);
            else Profiles.link(ctx, j.pkg, user);
        }
        for (int user : Packages.users(j.pkg)) if (j.grant && user != 0) PermissionPolicy.reconcileUser(j.pkg, user, !before.contains(user));
        Network.packagesChanged();
    }

    private static void linkMain(StoreJobs.Job j) throws Exception {
        List<String> grants = PermissionPolicy.atInstall(Packages.known(j.pkg), j.grant, 0);
        boolean linked = false;
        try {
            Profiles.link(ctx, j.pkg, 0);
            linked = true;
            PermissionPolicy.grant(ctx.getPackageManager(), j.pkg, grants, Process.myUserHandle());
        } finally {
            if (!linked) PermissionPolicy.installFailed(j.pkg);
        }
        PermissionPolicy.installed(j.pkg, grants, 0);
    }

    private static void at(StoreJobs.Job j, String stage, long bytes, long total) throws Bundles.Fail {
        String stopped = jobs.stopped(j);
        if (stopped != null) throw new Bundles.Fail(stopped, "stopped");
        jobs.progress(j, stage, bytes, total);
        try {
            JSONObject o = new JSONObject().put("id", j.id).put("package", j.pkg).put("stage", stage);
            if (bytes >= 0) o.put("bytes", bytes);
            if (total >= 0) o.put("total", total);
            Server.emit("store.progress", o);
        } catch (org.json.JSONException ignored) {
        }
    }

    private static void failed(StoreJobs.Job j, String code, String message, List<Integer> users) {
        try {
            JSONObject o = new JSONObject().put("id", j.id).put("package", j.pkg).put("versionCode", j.versionCode)
                    .put("code", code).put("message", message == null ? "" : message);
            if (users != null) o.put("installed", true).put("users", new JSONArray(users));
            Server.emit("store.failed", o);
        } catch (org.json.JSONException ignored) {
        }
    }
}
