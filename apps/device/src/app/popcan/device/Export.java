package app.popcan.device;

import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.content.pm.SigningInfo;
import java.io.FileInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.Semaphore;
import java.util.regex.Pattern;
import org.json.JSONArray;
import org.json.JSONObject;

final class Export {
    private static final int MAX = 4;
    private static final Semaphore slots = new Semaphore(MAX);
    private static final Pattern SPLIT = Pattern.compile("[A-Za-z0-9._-]{1,200}");
    private static final long FLAGS = PackageManager.GET_SIGNING_CERTIFICATES | PackageManager.MATCH_DIRECT_BOOT_AWARE
            | PackageManager.MATCH_DIRECT_BOOT_UNAWARE | PackageManager.MATCH_DISABLED_COMPONENTS;

    private Export() {}

    static final class Entry {
        final String name;
        final String split;
        final String path;

        Entry(String name, String split, String path) {
            this.name = name;
            this.split = split;
            this.path = path;
        }
    }

    private static PackageInfo info(Context c, String pkg, int user) throws Exception {
        try {
            return Profiles.pm(c, user).getPackageInfo(pkg, PackageManager.PackageInfoFlags.of(FLAGS));
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed" + (user != 0 ? " in user " + user : ""));
        }
    }

    static List<Entry> entries(PackageInfo pi) throws Server.Failure {
        ApplicationInfo ai = pi.applicationInfo;
        if (ai == null || ai.sourceDir == null) throw new Server.Failure("not_found", pi.packageName + " has no APK");
        List<Entry> out = new ArrayList<>();
        out.add(new Entry("base.apk", null, ai.sourceDir));
        String[] dirs = ai.splitSourceDirs, names = ai.splitNames;
        if (dirs != null) {
            for (int i = 0; i < dirs.length; i++) {
                String split = names != null && i < names.length ? names[i] : null;
                String safe = split != null && SPLIT.matcher(split).matches() ? split : String.valueOf(i);
                out.add(new Entry("split_" + safe + ".apk", split, dirs[i]));
            }
        }
        return out;
    }

    static JSONObject header(PackageInfo pi, List<Entry> entries, long[] sizes) throws Exception {
        JSONArray files = new JSONArray();
        long total = 0;
        for (int i = 0; i < entries.size(); i++) {
            Entry e = entries.get(i);
            JSONObject f = new JSONObject().put("name", e.name).put("size", sizes[i]);
            if (e.split != null) f.put("split", e.split);
            files.put(f);
            total += sizes[i];
        }
        JSONObject o = new JSONObject().put("package", pi.packageName).put("versionCode", pi.getLongVersionCode());
        if (pi.versionName != null) o.put("versionName", pi.versionName);
        signers(o, pi.signingInfo);
        return o.put("files", files).put("bytes", total);
    }

    static JSONObject describe(Context c, JSONObject p) throws Exception {
        PackageInfo pi = info(c, Limits.id(p, "package"), Profiles.named(c, p));
        List<Entry> entries = entries(pi);
        long[] sizes = new long[entries.size()];
        for (int i = 0; i < sizes.length; i++) sizes[i] = new java.io.File(entries.get(i).path).length();
        return header(pi, entries, sizes);
    }

    static void signers(JSONObject o, SigningInfo s) throws Exception {
        JSONArray current = new JSONArray();
        if (s != null) {
            Signature[] now = s.getApkContentsSigners();
            if (now != null) for (Signature sig : now) current.put(sha256(sig));
            if (!s.hasMultipleSigners() && s.hasPastSigningCertificates()) {
                JSONArray lineage = new JSONArray();
                for (Signature sig : s.getSigningCertificateHistory()) lineage.put(sha256(sig));
                o.put("signerLineage", lineage);
            }
        }
        o.put("signers", current);
    }

    static String sha256(Signature sig) {
        try {
            return Uploads.hex(MessageDigest.getInstance("SHA-256").digest(sig.toByteArray()));
        } catch (java.security.NoSuchAlgorithmException e) {
            throw new IllegalStateException(e);
        }
    }

    static void send(Context c, OutputStream out, JSONObject h) throws Exception {
        if (!slots.tryAcquire()) {
            Ops.reply(out, Ops.refusal("busy", "at most " + MAX + " exports at once"));
            return;
        }
        List<FileInputStream> files = new ArrayList<>();
        try {
            PackageInfo pi;
            List<Entry> entries;
            try {
                pi = info(c, Limits.id(h, "package"), Profiles.named(c, h));
                entries = entries(pi);
            } catch (Server.Failure f) {
                Ops.reply(out, Ops.refusal(f.code, f.getMessage()));
                return;
            }
            long[] sizes = new long[entries.size()];
            try {
                for (int i = 0; i < sizes.length; i++) {
                    FileInputStream f = new FileInputStream(entries.get(i).path);
                    files.add(f);
                    sizes[i] = f.getChannel().size();
                }
            } catch (IOException e) {
                Ops.reply(out, Ops.refusal("internal", "can't open the APKs: " + e.getMessage()));
                return;
            }
            Ops.reply(out, header(pi, entries, sizes).put("ok", true));
            JSONArray sums = new JSONArray();
            byte[] buf = new byte[1 << 20];
            for (int i = 0; i < sizes.length; i++) {
                MessageDigest sha = MessageDigest.getInstance("SHA-256");
                InputStream in = files.get(i);
                long left = sizes[i];
                while (left > 0) {
                    int n = in.read(buf, 0, (int) Math.min(buf.length, left));
                    if (n < 0) throw new IOException(entries.get(i).name + " shrank while it was sent");
                    out.write(buf, 0, n);
                    sha.update(buf, 0, n);
                    left -= n;
                }
                sums.put(Uploads.hex(sha.digest()));
            }
            Ops.reply(out, new JSONObject().put("ok", true).put("sha256", sums));
        } finally {
            for (FileInputStream f : files) {
                try {
                    f.close();
                } catch (IOException ignored) {
                }
            }
            slots.release();
        }
    }
}
