package app.popcan.device;

import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.os.Build;
import android.util.Log;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Iterator;
import java.util.List;
import java.util.TreeMap;
import java.util.UUID;
import java.util.regex.Pattern;
import java.util.zip.ZipEntry;
import java.util.zip.ZipInputStream;
import org.json.JSONArray;
import org.json.JSONObject;

final class SystemPackages {
    static final int MAX = 32;
    private static final int MAX_FILES = 256;
    private static final long MAX_LIBS = 2L << 30;
    private static final String BOOT = "/dev/.popcan-system-packages/boot.json";
    private static final String MOUNT = "/system/priv-app/user-";
    private static final Pattern SPLIT = Pattern.compile("[A-Za-z0-9._-]{1,200}");
    private static final int MATCH_FACTORY_ONLY = 0x00200000;
    private static final Pattern LIB = Pattern.compile("[A-Za-z0-9._+-]{1,200}\\.so");

    private static Context ctx;

    private SystemPackages() {}

    static void start(Context c) {
        ctx = c.getApplicationContext();
        Thread t = new Thread(SystemPackages::reconcile, "popcan-system-packages");
        t.setDaemon(true);
        t.start();
    }

    static File store() {
        return new File(ctx.getFilesDir(), "system-packages");
    }

    static boolean user(String pkg) {
        try {
            JSONArray list = read().getJSONArray("packages");
            for (int i = 0; i < list.length(); i++) {
                JSONObject e = list.getJSONObject(i);
                if (pkg.equals(e.optString("package")) && e.optString("state").equals("active")) return true;
            }
        } catch (IOException | org.json.JSONException e) {
            Log.w(App.TAG, "system packages: " + e);
        }
        return false;
    }

    static void refuse(Bundles.Plan plan) {
        String pkg = plan.base.pkg;
        if (pkg.equals("android")) plan.problem("blocked", "android is the framework");
        if (plan.info != null && plan.info.sharedUserId != null && plan.info.sharedUserId.startsWith("android.uid.")) {
            plan.problem("unsupported", "a system package can't share a platform uid (" + plan.info.sharedUserId + ")");
        }
        if (!plan.obb.isEmpty()) plan.problem("unsupported", "OBB files can't come with a system package; install them after it booted");
        PackageInfo factory = factory(pkg);
        if (factory != null && !mountedHere(factory.applicationInfo)) plan.problem("conflict", pkg + " is part of the image");
    }

    static synchronized JSONObject stage(Bundles.Plan plan, boolean grant) throws Bundles.Fail, IOException, org.json.JSONException {
        String pkg = plan.base.pkg;
        PermissionPolicy.hold(pkg, !grant);
        JSONObject state = read();
        JSONArray list = state.getJSONArray("packages");
        int kept = 0;
        for (int i = 0; i < list.length(); i++) {
            JSONObject e = list.getJSONObject(i);
            if (!e.getString("package").equals(pkg) && !e.getString("state").equals("pending-remove")) kept++;
        }
        if (kept >= MAX) throw new Bundles.Fail("storage", "at most " + MAX + " system packages");
        File root = store();
        if (!root.isDirectory() && !root.mkdirs()) throw new IOException("no store");
        open(root);
        File tmp = new File(root, "tmp-" + UUID.randomUUID());
        try {
            if (!tmp.mkdir()) throw new IOException("no staging directory");
            open(tmp);
            String isa = isa(plan);
            JSONArray files = new JSONArray();
            long libs = 0;
            for (Bundles.Part p : plan.chosen) {
                String name = p.split == null ? "base.apk" : "split_" + p.split + ".apk";
                if (p.split != null && !SPLIT.matcher(p.split).matches()) throw new Bundles.Fail("invalid", "split name " + p.split);
                File f = new File(tmp, name);
                try (InputStream in = p.open(); OutputStream out = new FileOutputStream(f)) {
                    copy(in, out, Uploads.MAX_SIZE);
                }
                if (isa != null) libs += extractLibs(f, isa, tmp, libs);
            }
            List<File> all = new ArrayList<>();
            collect(tmp, all);
            if (all.size() > MAX_FILES) throw new Bundles.Fail("invalid", "more than " + MAX_FILES + " files");
            TreeMap<String, String[]> sums = new TreeMap<>();
            for (File f : all) {
                String rel = tmp.toPath().relativize(f.toPath()).toString();
                f.setReadable(true, false);
                sums.put(rel, new String[] {sha256(f), Long.toString(f.length())});
            }
            MessageDigest md = MessageDigest.getInstance("SHA-256");
            for (var e : sums.entrySet()) {
                md.update((e.getKey() + "\0" + e.getValue()[0] + "\n").getBytes(StandardCharsets.UTF_8));
                files.put(new JSONObject().put("name", e.getKey()).put("sha256", e.getValue()[0]).put("size", Long.parseLong(e.getValue()[1])));
            }
            String id = Uploads.hex(md.digest()).substring(0, 16);
            File dir = new File(root, id);
            if (dir.exists()) Packages.delete(tmp);
            else if (!tmp.renameTo(dir)) throw new IOException("can't move the staged package");
            JSONArray next = new JSONArray();
            boolean replaces = false;
            for (int i = 0; i < list.length(); i++) {
                JSONObject e = list.getJSONObject(i);
                if (e.getString("id").equals(id)) continue;
                if (e.getString("package").equals(pkg)) {
                    if (e.getString("state").equals("pending-install")) {
                        Packages.delete(new File(root, e.getString("id")));
                        continue;
                    }
                    e.put("state", "pending-remove");
                    replaces = true;
                }
                next.put(e);
            }
            JSONObject entry = new JSONObject().put("id", id).put("package", pkg).put("state", "pending-install").put("files", files);
            next.put(entry);
            state.put("packages", next);
            JSONObject meta = meta();
            JSONObject m = new JSONObject().put("versionCode", plan.base.versionCode).put("grant", grant).put("granted", false);
            if (plan.info != null && plan.info.versionName != null) m.put("versionName", plan.info.versionName);
            if (plan.label != null) m.put("label", plan.label);
            meta.put(id, m);
            write(state, meta);
            return new JSONObject().put("id", id).put("replaces", replaces).put("rebootRequired", true);
        } catch (java.security.NoSuchAlgorithmException e) {
            throw new IOException(e);
        } finally {
            if (tmp.exists()) Packages.delete(tmp);
        }
    }

    static synchronized JSONObject list(JSONObject p) throws Exception {
        JSONObject state = read();
        JSONObject meta = meta();
        JSONObject boot = boot();
        PackageManager pm = ctx.getPackageManager();
        JSONArray out = new JSONArray();
        boolean reboot = false;
        JSONArray list = state.getJSONArray("packages");
        for (int i = 0; i < list.length(); i++) {
            JSONObject e = list.getJSONObject(i);
            String id = e.getString("id"), st = e.getString("state");
            reboot |= !st.equals("active");
            JSONObject o = new JSONObject().put("id", id).put("package", e.getString("package")).put("state", st);
            JSONObject m = meta.optJSONObject(id);
            if (m != null) {
                o.put("versionCode", m.optLong("versionCode"));
                if (m.has("versionName")) o.put("versionName", m.getString("versionName"));
                if (m.has("label")) o.put("label", m.getString("label"));
            }
            long bytes = 0;
            JSONArray files = e.getJSONArray("files");
            for (int j = 0; j < files.length(); j++) bytes += files.getJSONObject(j).optLong("size");
            o.put("files", files.length()).put("bytes", bytes);
            PackageInfo pi = installed(e.getString("package"));
            if (pi != null && pi.applicationInfo != null) {
                o.put("updatedOnData", (pi.applicationInfo.flags & ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) != 0);
                o.put("privileged", mountedHere(factoryInfo(pi.packageName)));
            }
            out.put(o);
        }
        JSONObject r = new JSONObject().put("packages", out).put("rebootRequired", reboot);
        if (boot.optBoolean("disabled")) r.put("disabled", true);
        return r;
    }

    static synchronized JSONObject remove(JSONObject p) throws Exception {
        String pkg = Limits.id(p, "package");
        JSONObject state = read();
        JSONArray list = state.getJSONArray("packages"), next = new JSONArray();
        String result = null;
        for (int i = 0; i < list.length(); i++) {
            JSONObject e = list.getJSONObject(i);
            if (!e.getString("package").equals(pkg)) {
                next.put(e);
                continue;
            }
            switch (e.getString("state")) {
                case "pending-install":
                    Packages.delete(new File(store(), e.getString("id")));
                    if (result == null) result = "dropped";
                    continue;
                case "active":
                    PackageInfo pi = installed(pkg);
                    if (pi != null && pi.applicationInfo != null && (pi.applicationInfo.flags & ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) != 0) {
                        Packages.uninstall(new JSONObject().put("package", pkg));
                    }
                    e.put("state", "pending-remove");
                    result = "pending-remove";
                    break;
                default:
                    result = "pending-remove";
                    break;
            }
            next.put(e);
        }
        if (result == null) throw new Server.Failure("not_found", "no system package " + pkg);
        state.put("packages", next);
        write(state, meta());
        return new JSONObject().put("package", pkg).put("state", result).put("rebootRequired", result.equals("pending-remove"));
    }

    private static synchronized void reconcile() {
        try {
            File root = store();
            File[] leftovers = root.listFiles((d, n) -> n.startsWith("tmp-"));
            if (leftovers != null) for (File f : leftovers) Packages.delete(f);
            JSONObject state = read();
            JSONObject meta = meta();
            JSONObject boot = boot();
            JSONArray mounted = boot.optJSONArray("mounted");
            List<String> ids = new ArrayList<>();
            for (int i = 0; mounted != null && i < mounted.length(); i++) ids.add(mounted.getJSONObject(i).optString("id"));
            JSONArray list = state.getJSONArray("packages"), next = new JSONArray();
            boolean changed = false;
            for (int i = 0; i < list.length(); i++) {
                JSONObject e = list.getJSONObject(i);
                String id = e.getString("id"), st = e.getString("state");
                if ((st.equals("pending-remove") || Services.managed(e.getString("package"))) && !new File(root, id).exists()) {
                    meta.remove(id);
                    changed = true;
                    continue;
                }
                if (st.equals("pending-install") && ids.contains(id)) {
                    e.put("state", "active");
                    changed = true;
                }
                JSONObject m = meta.optJSONObject(id);
                if (e.getString("state").equals("active") && m != null && m.optBoolean("grant") && !m.optBoolean("granted")) {
                    PermissionPolicy.reconcile(e.getString("package"));
                    m.put("granted", true);
                    changed = true;
                }
                next.put(e);
            }
            for (Iterator<String> it = meta.keys(); it.hasNext();) {
                String id = it.next();
                boolean known = false;
                for (int i = 0; i < next.length(); i++) known |= next.getJSONObject(i).getString("id").equals(id);
                if (!known) {
                    it.remove();
                    changed = true;
                }
            }
            if (changed) {
                state.put("packages", next);
                write(state, meta);
            }
        } catch (Exception e) {
            Log.w(App.TAG, "system packages: " + e);
        }
    }

    private static JSONObject read() throws IOException, org.json.JSONException {
        File f = new File(store(), "state.json");
        if (!f.exists()) return new JSONObject().put("version", 1).put("packages", new JSONArray());
        return new JSONObject(new String(Files.readAllBytes(f.toPath()), StandardCharsets.UTF_8));
    }

    private static JSONObject meta() throws IOException, org.json.JSONException {
        File f = new File(store(), "meta.json");
        if (!f.exists()) return new JSONObject();
        return new JSONObject(new String(Files.readAllBytes(f.toPath()), StandardCharsets.UTF_8));
    }

    private static JSONObject boot() {
        try {
            return new JSONObject(new String(Files.readAllBytes(new File(BOOT).toPath()), StandardCharsets.UTF_8));
        } catch (IOException | org.json.JSONException e) {
            return new JSONObject();
        }
    }

    private static void write(JSONObject state, JSONObject meta) throws IOException, org.json.JSONException {
        JSONObject s = new JSONObject().put("version", 1).put("packages", state.getJSONArray("packages"));
        atomic(new File(store(), "meta.json"), meta.toString());
        atomic(new File(store(), "state.json"), s.toString());
    }

    private static void atomic(File f, String text) throws IOException {
        File tmp = new File(f.getParentFile(), "." + f.getName() + ".tmp");
        try (FileOutputStream out = new FileOutputStream(tmp)) {
            out.write(text.getBytes(StandardCharsets.UTF_8));
            out.getFD().sync();
        }
        tmp.setReadable(true, false);
        if (!tmp.renameTo(f)) throw new IOException("can't replace " + f.getName());
    }

    private static void open(File dir) {
        dir.setReadable(true, false);
        dir.setExecutable(true, false);
    }

    private static String isa(Bundles.Plan plan) {
        for (String abi : Build.SUPPORTED_ABIS) {
            if (!plan.abis.contains(abi)) continue;
            if (abi.equals("arm64-v8a")) return "arm64";
            if (abi.equals("x86_64")) return "x86_64";
        }
        return null;
    }

    private static long extractLibs(File apk, String isa, File dir, long already) throws IOException, Bundles.Fail {
        String abi = isa.equals("arm64") ? "arm64-v8a" : "x86_64";
        String prefix = "lib/" + abi + "/";
        long total = 0;
        try (ZipInputStream z = new ZipInputStream(new FileInputStream(apk))) {
            for (ZipEntry e; (e = z.getNextEntry()) != null;) {
                String n = e.getName();
                if (e.isDirectory() || !n.startsWith(prefix)) continue;
                String name = n.substring(prefix.length());
                if (!LIB.matcher(name).matches()) continue;
                File libDir = new File(dir, "lib/" + isa);
                if (!libDir.isDirectory()) {
                    libDir.mkdirs();
                    open(libDir.getParentFile());
                    open(libDir);
                }
                try (OutputStream out = new FileOutputStream(new File(libDir, name))) {
                    total += copy(z, out, MAX_LIBS - already - total);
                }
            }
        }
        return total;
    }

    private static long copy(InputStream in, OutputStream out, long max) throws IOException, Bundles.Fail {
        byte[] buf = new byte[1 << 20];
        long n = 0;
        for (int r; (r = in.read(buf)) > 0;) {
            n += r;
            if (n > max) throw new Bundles.Fail("invalid", "a file expands beyond " + max + " bytes");
            out.write(buf, 0, r);
        }
        return n;
    }

    private static void collect(File dir, List<File> out) {
        File[] children = dir.listFiles();
        if (children == null) return;
        for (File c : children) {
            if (c.isDirectory()) collect(c, out);
            else out.add(c);
        }
    }

    private static String sha256(File f) throws IOException {
        try (InputStream in = new FileInputStream(f)) {
            MessageDigest md = MessageDigest.getInstance("SHA-256");
            byte[] buf = new byte[1 << 20];
            for (int r; (r = in.read(buf)) > 0;) md.update(buf, 0, r);
            return Uploads.hex(md.digest());
        } catch (java.security.NoSuchAlgorithmException e) {
            throw new IOException(e);
        }
    }

    private static boolean mountedHere(ApplicationInfo ai) {
        return ai != null && ai.sourceDir != null && ai.sourceDir.startsWith(MOUNT);
    }

    private static PackageInfo factory(String pkg) {
        try {
            return ctx.getPackageManager().getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(MATCH_FACTORY_ONLY | PackageManager.MATCH_UNINSTALLED_PACKAGES));
        } catch (PackageManager.NameNotFoundException e) {
            return null;
        }
    }

    private static ApplicationInfo factoryInfo(String pkg) {
        PackageInfo pi = factory(pkg);
        return pi == null ? null : pi.applicationInfo;
    }

    private static PackageInfo installed(String pkg) {
        try {
            return ctx.getPackageManager().getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(PackageManager.MATCH_UNINSTALLED_PACKAGES));
        } catch (PackageManager.NameNotFoundException e) {
            return null;
        }
    }
}
