package app.popcan.device;

import android.net.LocalSocket;
import android.os.Environment;
import android.util.Log;
import java.io.BufferedInputStream;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.RandomAccessFile;
import java.nio.file.DirectoryNotEmptyException;
import java.nio.file.FileAlreadyExistsException;
import java.nio.file.LinkOption;
import java.nio.file.NoSuchFileException;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.nio.file.attribute.BasicFileAttributes;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Locale;
import org.json.JSONArray;
import org.json.JSONObject;

final class Storage {
    static final String SOCKET = "popcan.files";
    private static final String EMULATED = "/storage/emulated/";
    private static final int MAX_PATH = 4096;
    private static final int MAX_LIST = 5000;
    private static final long MAX_WRITE = 64L << 30;

    private Storage() {}

    static void start(App a) {
        Ops.serve(SOCKET, 4, Storage::session);
    }

    /** The shared storage of a user; a profile that does not run has none. */
    private static File root(int user) throws Server.Failure {
        if (user == 0) return Environment.getExternalStorageDirectory();
        try {
            if (Profiles.hasStorage(App.instance, user)) return new File(EMULATED + user);
        } catch (Exception e) {
            throw new Server.Failure("internal", e.toString());
        }
        throw new Server.Failure("not_found", "no running profile user " + user);
    }

    private static boolean isRoot(File f) {
        return rel(f).equals("/");
    }

    private static JSONObject of(JSONObject p, JSONObject out) throws Exception {
        int user = Apps.user(p);
        return user == 0 ? out : out.put("user", user);
    }

    static File resolve(JSONObject p, String key) throws Server.Failure {
        Object v = p.opt(key);
        if (!(v instanceof String)) throw new Server.Failure("bad_params", key + " must be a path");
        String s = (String) v;
        if (s.length() > MAX_PATH || s.indexOf('\0') >= 0) throw new Server.Failure("bad_params", key + " is too long or holds NUL");
        List<String> segs = new ArrayList<>();
        for (String seg : s.split("/")) {
            if (seg.isEmpty() || seg.equals(".")) continue;
            if (seg.equals("..")) throw new Server.Failure("bad_params", key + " must not contain ..");
            segs.add(seg);
        }
        if (segs.size() >= 2 && segs.get(0).toLowerCase(Locale.ROOT).equals("android")) {
            String second = segs.get(1).toLowerCase(Locale.ROOT);
            if (second.equals("data") || second.equals("obb")) {
                throw new Server.Failure("rejected", "app-specific storage is reached through appdata export and import");
            }
        }
        File root = root(Apps.user(p)), f = root;
        for (String seg : segs) f = new File(f, seg);
        try {
            String base = root.getCanonicalPath();
            String c = f.getCanonicalPath();
            if (!c.equals(base) && !c.startsWith(base + "/")) throw new Server.Failure("rejected", key + " leaves shared storage");
        } catch (IOException e) {
            throw new Server.Failure("internal", e.toString());
        }
        return f;
    }

    static String rel(File f) {
        String p = f.getPath();
        int end = p.indexOf('/', EMULATED.length());
        return end < 0 ? "/" : p.substring(end);
    }

    private static JSONObject describe(File f, String name) throws Exception {
        BasicFileAttributes a = java.nio.file.Files.readAttributes(f.toPath(), BasicFileAttributes.class, LinkOption.NOFOLLOW_LINKS);
        String type = a.isDirectory() ? "dir" : a.isRegularFile() ? "file" : a.isSymbolicLink() ? "link" : "other";
        JSONObject o = new JSONObject();
        if (name != null) o.put("name", name);
        return o.put("type", type).put("size", a.isRegularFile() ? a.size() : 0).put("mtime", a.lastModifiedTime().toMillis());
    }

    static JSONObject list(JSONObject p) throws Exception {
        File d = resolve(p.has("path") ? p : new JSONObject(p.toString()).put("path", "/"), "path");
        if (!d.isDirectory()) throw new Server.Failure("not_found", "no directory " + rel(d));
        String[] names = d.list();
        if (names == null) throw new Server.Failure("rejected", "can't list " + rel(d));
        Arrays.sort(names);
        int offset = Math.max(0, p.optInt("offset", 0));
        int limit = Math.max(1, Math.min(MAX_LIST, p.optInt("limit", 500)));
        JSONArray out = new JSONArray();
        for (int i = offset; i < names.length && out.length() < limit; i++) {
            try {
                out.put(describe(new File(d, names[i]), names[i]));
            } catch (NoSuchFileException ignored) {
            }
        }
        return of(p, new JSONObject().put("path", rel(d)).put("entries", out).put("total", names.length));
    }

    static JSONObject stat(JSONObject p) throws Exception {
        File f = resolve(p, "path");
        try {
            return describe(f, null).put("path", rel(f));
        } catch (NoSuchFileException e) {
            throw new Server.Failure("not_found", "nothing at " + rel(f));
        }
    }

    static JSONObject mkdir(JSONObject p) throws Exception {
        File f = resolve(p, "path");
        if (f.isDirectory()) return of(p, new JSONObject().put("path", rel(f)).put("created", false));
        if (f.exists()) throw new Server.Failure("conflict", rel(f) + " is a file");
        if (!f.mkdirs()) throw new Server.Failure("rejected", "can't create " + rel(f));
        return of(p, new JSONObject().put("path", rel(f)).put("created", true));
    }

    static JSONObject move(JSONObject p) throws Exception {
        File from = resolve(p, "from"), to = resolve(p, "to");
        if (isRoot(from) || isRoot(to)) throw new Server.Failure("rejected", "the storage root can't be moved");
        if (!from.exists()) throw new Server.Failure("not_found", "nothing at " + rel(from));
        if (to.getPath().startsWith(from.getPath() + "/")) throw new Server.Failure("bad_params", "can't move a directory into itself");
        File parent = to.getParentFile();
        if (parent != null && !parent.isDirectory() && !parent.mkdirs()) throw new Server.Failure("rejected", "can't create " + rel(parent));
        try {
            if (p.optBoolean("overwrite", false)) java.nio.file.Files.move(from.toPath(), to.toPath(), StandardCopyOption.REPLACE_EXISTING);
            else java.nio.file.Files.move(from.toPath(), to.toPath());
        } catch (FileAlreadyExistsException e) {
            throw new Server.Failure("conflict", rel(to) + " exists");
        } catch (DirectoryNotEmptyException e) {
            throw new Server.Failure("conflict", rel(to) + " is a directory that isn't empty");
        }
        Saved.ownMoved(Apps.user(p), rel(from), rel(to));
        return of(p, new JSONObject().put("from", rel(from)).put("to", rel(to)));
    }

    static JSONObject delete(JSONObject p) throws Exception {
        File f = resolve(p, "path");
        if (isRoot(f)) throw new Server.Failure("rejected", "the storage root can't be deleted");
        if (!f.exists() && !java.nio.file.Files.isSymbolicLink(f.toPath())) throw new Server.Failure("not_found", "nothing at " + rel(f));
        boolean dir = java.nio.file.Files.isDirectory(f.toPath(), LinkOption.NOFOLLOW_LINKS);
        String[] kids = dir ? f.list() : null;
        if (dir && kids != null && kids.length > 0 && !p.optBoolean("recursive", false)) {
            throw new Server.Failure("conflict", rel(f) + " isn't empty; pass recursive");
        }
        int[] n = {0};
        remove(f.toPath(), n, 0);
        return of(p, new JSONObject().put("path", rel(f)).put("deleted", n[0]));
    }

    private static void remove(Path p, int[] n, int depth) throws Exception {
        if (depth > 64) throw new Server.Failure("rejected", "directory tree too deep");
        if (java.nio.file.Files.isDirectory(p, LinkOption.NOFOLLOW_LINKS)) {
            String[] kids = p.toFile().list();
            if (kids != null) for (String k : kids) remove(p.resolve(k), n, depth + 1);
        }
        java.nio.file.Files.deleteIfExists(p);
        n[0]++;
    }

    private static void session(LocalSocket s) {
        OutputStream out = null;
        try {
            s.setSoTimeout(60000);
            InputStream in = new BufferedInputStream(s.getInputStream(), 1 << 16);
            out = s.getOutputStream();
            JSONObject h;
            try {
                h = new JSONObject(DataHelper.line(in, 8192));
            } catch (org.json.JSONException e) {
                throw new Server.Failure("bad_params", "the header is not a JSON object");
            }
            String op = h.optString("op", "");
            if (op.equals("read")) read(h, out);
            else if (op.equals("write")) write(h, in, out);
            else throw new Server.Failure("bad_params", "op must be read or write");
        } catch (Server.Failure f) {
            if (out != null) {
                try {
                    Ops.reply(out, Ops.refusal(f.code, f.getMessage()));
                } catch (IOException ignored) {
                }
            }
        } catch (Exception e) {
            Log.d(App.TAG, "files: " + e);
        }
    }

    private static long number(JSONObject h, String key, long def) throws Server.Failure {
        if (!h.has(key)) return def;
        if (!(h.opt(key) instanceof Number)) throw new Server.Failure("bad_params", key + " must be a number");
        long v = h.optLong(key);
        if (v < 0) throw new Server.Failure("bad_params", key + " must not be negative");
        return v;
    }

    private static void read(JSONObject h, OutputStream out) throws Exception {
        File f = resolve(h, "path");
        if (!java.nio.file.Files.isRegularFile(f.toPath(), LinkOption.NOFOLLOW_LINKS)) throw new Server.Failure("not_found", "no file " + rel(f));
        try (RandomAccessFile r = new RandomAccessFile(f, "r")) {
            long total = r.length();
            long offset = Math.min(number(h, "offset", 0), total);
            long size = Math.min(number(h, "size", total - offset), total - offset);
            r.seek(offset);
            Ops.reply(out, new JSONObject().put("ok", true).put("size", size).put("total", total).put("offset", offset));
            byte[] buf = new byte[1 << 16];
            long left = size;
            while (left > 0) {
                int n = r.read(buf, 0, (int) Math.min(buf.length, left));
                if (n < 0) break;
                out.write(buf, 0, n);
                left -= n;
            }
            if (left > 0) {
                byte[] zero = new byte[(int) Math.min(buf.length, left)];
                while (left > 0) {
                    int n = (int) Math.min(zero.length, left);
                    out.write(zero, 0, n);
                    left -= n;
                }
            }
            out.flush();
        }
    }

    private static void write(JSONObject h, InputStream in, OutputStream out) throws Exception {
        File f = resolve(h, "path");
        if (isRoot(f) || f.isDirectory()) throw new Server.Failure("conflict", rel(f) + " is a directory");
        if (java.nio.file.Files.isSymbolicLink(f.toPath())) throw new Server.Failure("rejected", rel(f) + " is a link");
        long size = number(h, "size", -1);
        if (size < 0 || size > MAX_WRITE) throw new Server.Failure("bad_params", "size must be 0 to " + MAX_WRITE + " bytes");
        boolean append = h.has("offset");
        long offset = number(h, "offset", 0);
        File parent = f.getParentFile();
        if (parent != null && !parent.isDirectory() && !h.has("expect")) {
            if (!h.optBoolean("mkdirs", true) || !parent.mkdirs()) throw new Server.Failure("not_found", "no directory " + rel(parent));
        }
        if (root(Apps.user(h)).getUsableSpace() < size + Uploads.RESERVE) throw new Server.Failure("storage", "not enough free space for " + size + " bytes");
        if (h.has("expect")) {
            replace(f, h, size, append, in, out);
            return;
        }
        MessageDigest sha = MessageDigest.getInstance("SHA-256");
        try (RandomAccessFile w = new RandomAccessFile(f, "rw")) {
            if (!append) w.setLength(0);
            else if (offset > w.length()) throw new Server.Failure("bad_params", "offset is past the end of the file (" + w.length() + " bytes)");
            w.seek(offset);
            Ops.reply(out, new JSONObject().put("ok", true));
            byte[] buf = new byte[1 << 16];
            long left = size;
            while (left > 0) {
                int n = in.read(buf, 0, (int) Math.min(buf.length, left));
                if (n < 0) throw new Server.Failure("bad_params", "closed " + left + " bytes short");
                w.write(buf, 0, n);
                sha.update(buf, 0, n);
                left -= n;
            }
            w.getFD().sync();
            Saved.own(Apps.user(h), rel(f));
            Ops.reply(out, of(h, new JSONObject().put("ok", true).put("path", rel(f)).put("size", size).put("total", w.length()).put("sha256", Uploads.hex(sha.digest()))));
        }
    }

    private static void replace(File f, JSONObject h, long size, boolean append, InputStream in, OutputStream out) throws Exception {
        JSONObject was = h.optJSONObject("expect");
        if (was == null || !was.has("size") || !was.has("mtime")) throw new Server.Failure("bad_params", "expect must hold size and mtime");
        if (append) throw new Server.Failure("bad_params", "expect replaces the whole file, so it takes no offset");
        if (size > Overwrite.MAX_BYTES) throw new Server.Failure("bad_params", "with expect the size is at most " + Overwrite.MAX_BYTES + " bytes");
        long wasSize = number(was, "size", 0), wasTime = number(was, "mtime", 0);
        if (!Overwrite.same(f.toPath(), wasSize, wasTime)) throw changed(f);
        Ops.reply(out, new JSONObject().put("ok", true));
        byte[] b = new byte[(int) size];
        for (int at = 0; at < b.length; ) {
            int n = in.read(b, at, b.length - at);
            if (n < 0) throw new Server.Failure("bad_params", "closed " + (b.length - at) + " bytes short");
            at += n;
        }
        if (!Overwrite.replace(f.toPath(), b, wasSize, wasTime)) throw changed(f);
        Saved.own(Apps.user(h), rel(f));
        String sum = Uploads.hex(MessageDigest.getInstance("SHA-256").digest(b));
        Ops.reply(out, of(h, new JSONObject().put("ok", true).put("path", rel(f)).put("size", size).put("total", size).put("sha256", sum)));
    }

    private static Server.Failure changed(File f) {
        return new Server.Failure("conflict", rel(f) + " isn't the file that was read any more");
    }
}
