package app.popcan.device;

import android.content.Context;
import android.content.pm.PackageManager;
import android.net.LocalSocket;
import android.os.Environment;
import android.os.SystemClock;
import android.os.storage.StorageManager;
import android.util.Log;
import java.io.BufferedInputStream;
import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import org.json.JSONArray;
import org.json.JSONObject;

final class AppData {
    static final String SOCKET = "popcan.appdata";
    private static final int MAX_SQL_AUDIT = 4096;
    private static App app;

    private AppData() {}

    static void start(App a) {
        app = a;
        Ops.serve(SOCKET, 2, AppData::session);
    }

    private static String target(Context c, JSONObject p, int user) throws Server.Failure {
        String pkg = Limits.id(p, "package");
        if (pkg.equals(c.getPackageName())) throw new Server.Failure("rejected", "the system app's own data is not exported or replaced");
        if (user != 0) Profiles.require(c, user);
        try {
            Apps.packageUid(c, pkg, user);
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed" + (user == 0 ? "" : " in user " + user));
        }
        return pkg;
    }

    private static void audit(JSONObject o, long started, Server.Failure f) {
        try {
            o.put("ok", f == null).put("ms", SystemClock.elapsedRealtime() - started);
            if (f != null) o.put("code", f.code);
            Server.emit("appdata.audit", o);
        } catch (org.json.JSONException ignored) {
        }
    }

    static JSONObject databases(Context c, JSONObject p) throws Exception {
        long t0 = SystemClock.elapsedRealtime();
        JSONObject a = new JSONObject().put("op", "databases");
        Server.Failure fail = null;
        try {
            int user = Apps.user(p);
            String pkg = target(c, p, user);
            a.put("package", pkg);
            if (user != 0) a.put("user", user);
            JSONObject req = new JSONObject().put("op", "databases").put("package", pkg);
            if (user != 0) req.put("user", user);
            JSONObject r = DataHelper.call(req, 15000);
            r.put("package", pkg);
            if (user != 0) r.put("user", user);
            return r;
        } catch (Server.Failure f) {
            fail = f;
            throw f;
        } finally {
            audit(a, t0, fail);
        }
    }

    static JSONObject query(Context c, JSONObject p) throws Exception {
        long t0 = SystemClock.elapsedRealtime();
        JSONObject a = new JSONObject().put("op", "query");
        Server.Failure fail = null;
        try {
            int user = Apps.user(p);
            String pkg = target(c, p, user);
            a.put("package", pkg);
            if (user != 0) a.put("user", user);
            if (p.has("readOnly") && !p.optBoolean("readOnly", false)) throw new Server.Failure("bad_params", "only read-only queries are supported");
            String db = Limits.id(p, "db");
            Object sql = p.opt("sql");
            if (!(sql instanceof String)) throw new Server.Failure("bad_params", "sql must be a string");
            String s = (String) sql;
            a.put("db", db).put("sql", s.length() > MAX_SQL_AUDIT ? s.substring(0, MAX_SQL_AUDIT) : s);
            JSONObject req = new JSONObject().put("op", "query").put("package", pkg).put("db", db).put("sql", s);
            if (user != 0) req.put("user", user);
            for (String k : new String[] {"maxRows", "maxBytes", "timeoutMs"}) {
                if (p.has(k)) req.put(k, Math.max(1, p.optInt(k, 0)));
            }
            int timeout = Math.min(30000, Math.max(1000, p.optInt("timeoutMs", 5000))) + 10000;
            JSONObject r = DataHelper.call(req, timeout);
            a.put("rows", r.optJSONArray("rows") != null ? r.optJSONArray("rows").length() : 0);
            return r;
        } catch (Server.Failure f) {
            fail = f;
            throw f;
        } finally {
            audit(a, t0, fail);
        }
    }

    static JSONObject images(Context c, JSONObject p) throws Exception {
        long t0 = SystemClock.elapsedRealtime();
        JSONObject a = new JSONObject().put("op", "images");
        Server.Failure fail = null;
        try {
            int user = Apps.user(p);
            String pkg = target(c, p, user);
            a.put("package", pkg);
            if (user != 0) a.put("user", user);
            JSONObject req = new JSONObject().put("op", "images").put("package", pkg);
            if (user != 0) req.put("user", user);
            if (p.has("since")) req.put("since", Math.max(0L, p.optLong("since", 0)));
            if (p.has("max")) req.put("max", Math.max(1, p.optInt("max", 0)));
            JSONObject r = DataHelper.call(req, 25000);
            JSONArray list = r.optJSONArray("images");
            a.put("entries", list != null ? list.length() : 0);
            r.put("package", pkg);
            if (user != 0) r.put("user", user);
            return r;
        } catch (Server.Failure f) {
            fail = f;
            throw f;
        } finally {
            audit(a, t0, fail);
        }
    }

    static JSONObject image(Context c, JSONObject p) throws Exception {
        long t0 = SystemClock.elapsedRealtime();
        JSONObject a = new JSONObject().put("op", "image");
        Server.Failure fail = null;
        try {
            int user = Apps.user(p);
            String pkg = target(c, p, user);
            a.put("package", pkg);
            if (user != 0) a.put("user", user);
            Object path = p.opt("path");
            if (!(path instanceof String)) throw new Server.Failure("bad_params", "path must be a string");
            a.put("path", path);
            JSONObject req = new JSONObject().put("op", "image").put("package", pkg).put("path", path).put("offset", Math.max(0L, p.optLong("offset", 0)));
            if (user != 0) req.put("user", user);
            JSONObject r = DataHelper.call(req, 15000);
            a.put("bytes", r.optLong("size", 0));
            r.put("package", pkg);
            if (user != 0) r.put("user", user);
            return r;
        } catch (Server.Failure f) {
            fail = f;
            throw f;
        } finally {
            audit(a, t0, fail);
        }
    }

    static JSONObject list(Context c, JSONObject p) throws Exception {
        long t0 = SystemClock.elapsedRealtime();
        JSONObject a = new JSONObject().put("op", "list");
        Server.Failure fail = null;
        try {
            int user = Apps.user(p);
            String pkg = target(c, p, user);
            String part = part(p);
            String path = p.has("path") ? pathStr(p, "path") : "/";
            a.put("package", pkg).put("part", part).put("path", path);
            if (user != 0) a.put("user", user);
            JSONObject req = new JSONObject().put("op", "list").put("package", pkg).put("part", part).put("path", path);
            if (user != 0) req.put("user", user);
            if (p.has("offset")) req.put("offset", Math.max(0L, p.optLong("offset", 0)));
            if (p.has("limit")) req.put("limit", Math.max(1, p.optInt("limit", 500)));
            JSONObject r = DataHelper.call(req, 15000);
            JSONArray entries = r.optJSONArray("entries");
            a.put("entries", entries != null ? entries.length() : 0);
            r.put("package", pkg);
            if (user != 0) r.put("user", user);
            return r;
        } catch (Server.Failure f) {
            fail = f;
            throw f;
        } finally {
            audit(a, t0, fail);
        }
    }

    static JSONObject stat(Context c, JSONObject p) throws Exception {
        long t0 = SystemClock.elapsedRealtime();
        JSONObject a = new JSONObject().put("op", "stat");
        Server.Failure fail = null;
        try {
            int user = Apps.user(p);
            String pkg = target(c, p, user);
            String part = part(p);
            String path = pathStr(p, "path");
            a.put("package", pkg).put("part", part).put("path", path);
            if (user != 0) a.put("user", user);
            JSONObject req = new JSONObject().put("op", "stat").put("package", pkg).put("part", part).put("path", path);
            if (user != 0) req.put("user", user);
            JSONObject r = DataHelper.call(req, 15000);
            r.put("package", pkg);
            if (user != 0) r.put("user", user);
            return r;
        } catch (Server.Failure f) {
            fail = f;
            throw f;
        } finally {
            audit(a, t0, fail);
        }
    }

    static JSONObject mkdir(Context c, JSONObject p) throws Exception {
        long t0 = SystemClock.elapsedRealtime();
        JSONObject a = new JSONObject().put("op", "mkdir");
        Server.Failure fail = null;
        try {
            int user = Apps.user(p);
            String pkg = target(c, p, user);
            String part = part(p);
            String path = pathStr(p, "path");
            a.put("package", pkg).put("part", part).put("path", path);
            if (user != 0) a.put("user", user);
            ensureExternalPart(pkg, user, part);
            JSONObject req = new JSONObject().put("op", "mkdir").put("package", pkg).put("part", part).put("path", path);
            if (user != 0) req.put("user", user);
            JSONObject r = DataHelper.call(req, 15000);
            r.put("package", pkg);
            if (user != 0) r.put("user", user);
            return r;
        } catch (Server.Failure f) {
            fail = f;
            throw f;
        } finally {
            audit(a, t0, fail);
        }
    }

    static JSONObject move(Context c, JSONObject p) throws Exception {
        long t0 = SystemClock.elapsedRealtime();
        JSONObject a = new JSONObject().put("op", "move");
        Server.Failure fail = null;
        try {
            int user = Apps.user(p);
            String pkg = target(c, p, user);
            String part = part(p);
            String from = pathStr(p, "from");
            String to = pathStr(p, "to");
            a.put("package", pkg).put("part", part).put("path", to);
            if (user != 0) a.put("user", user);
            ensureExternalPart(pkg, user, part);
            JSONObject req = new JSONObject().put("op", "move").put("package", pkg).put("part", part).put("from", from).put("to", to).put("overwrite", p.optBoolean("overwrite", false));
            if (user != 0) req.put("user", user);
            JSONObject r = DataHelper.call(req, 30000);
            r.put("package", pkg);
            if (user != 0) r.put("user", user);
            return r;
        } catch (Server.Failure f) {
            fail = f;
            throw f;
        } finally {
            audit(a, t0, fail);
        }
    }

    static JSONObject delete(Context c, JSONObject p) throws Exception {
        long t0 = SystemClock.elapsedRealtime();
        JSONObject a = new JSONObject().put("op", "delete");
        Server.Failure fail = null;
        try {
            int user = Apps.user(p);
            String pkg = target(c, p, user);
            String part = part(p);
            String path = pathStr(p, "path");
            a.put("package", pkg).put("part", part).put("path", path);
            if (user != 0) a.put("user", user);
            JSONObject req = new JSONObject().put("op", "delete").put("package", pkg).put("part", part).put("path", path).put("recursive", p.optBoolean("recursive", false));
            if (user != 0) req.put("user", user);
            JSONObject r = DataHelper.call(req, 120000);
            r.put("package", pkg);
            if (user != 0) r.put("user", user);
            return r;
        } catch (Server.Failure f) {
            fail = f;
            throw f;
        } finally {
            audit(a, t0, fail);
        }
    }

    private static String pathStr(JSONObject o, String key) throws Server.Failure {
        Object v = o.opt(key);
        if (!(v instanceof String)) throw new Server.Failure("bad_params", key + " must be a string");
        String s = (String) v;
        if (s.length() > 4096 || s.indexOf('\0') >= 0) throw new Server.Failure("bad_params", key + " is too long or holds NUL");
        return s;
    }

    private static String part(JSONObject p) throws Server.Failure {
        if (!p.has("part")) return "data";
        Object v = p.opt("part");
        if (!(v instanceof String)) throw new Server.Failure("bad_params", "part must be a string");
        String part = (String) v;
        if (part.isEmpty()) return "data";
        if (!part.equals("data") && !part.equals("user_de") && !part.equals("external") && !part.equals("obb")) {
            throw new Server.Failure("bad_params", "part must be data, user_de, external, or obb");
        }
        return part;
    }

    private static void ensureExternalPart(String pkg, int user, String part) throws Server.Failure {
        String sub = part.equals("external") ? "Android/data/" : part.equals("obb") ? "Android/obb/" : null;
        if (sub == null) return;
        if (user != 0) throw new Server.Failure("bad_params", "external and obb parts are only supported for user 0");
        File dir = new File(Environment.getExternalStorageDirectory(), sub + pkg);
        if (!dir.isDirectory() && !dir.mkdirs()) throw new Server.Failure("storage", "can't create " + sub + pkg);
        try {
            StorageManager sm = app.getSystemService(StorageManager.class);
            sm.getClass().getMethod("fixupAppDir", File.class).invoke(sm, dir);
        } catch (ReflectiveOperationException e) {
            throw new Server.Failure("storage", "can't give " + sub + pkg + " to the app: " + e);
        }
    }

    private static void ensureExternal(String pkg, int user, JSONArray parts) throws Server.Failure {
        for (int i = 0; i < parts.length(); i++) {
            ensureExternalPart(pkg, user, parts.optString(i));
        }
    }

    private static void session(LocalSocket s) {
        long t0 = SystemClock.elapsedRealtime();
        JSONObject a = new JSONObject();
        Server.Failure fail = null;
        long bytes = 0;
        OutputStream out = null;
        try {
            a.put("peerUid", Ops.peer(s));
            s.setSoTimeout(60000);
            InputStream in = new BufferedInputStream(s.getInputStream(), 1 << 16);
            out = s.getOutputStream();
            JSONObject h;
            try {
                h = new JSONObject(Camera.line(in));
            } catch (org.json.JSONException e) {
                throw new Server.Failure("bad_params", "the header is not a JSON object");
            }
            String op = h.optString("op", "");
            a.put("op", op);
            if (!op.equals("export") && !op.equals("import") && !op.equals("read") && !op.equals("write")) {
                throw new Server.Failure("bad_params", "op must be export, import, read, or write");
            }
            int user = Apps.user(h);
            String pkg = target(app, h, user);
            a.put("package", pkg);
            if (user != 0) a.put("user", user);
            if (op.equals("read") || op.equals("write")) {
                String part = part(h);
                String path = pathStr(h, "path");
                a.put("part", part).put("path", path);
                JSONObject req = new JSONObject().put("op", op).put("package", pkg).put("part", part).put("path", path);
                if (user != 0) req.put("user", user);
                long size = 0;
                if (op.equals("read")) {
                    if (h.has("offset")) {
                        if (!(h.opt("offset") instanceof Number)) throw new Server.Failure("bad_params", "offset must be a number");
                        long off = h.getLong("offset");
                        if (off < 0) throw new Server.Failure("bad_params", "offset must not be negative");
                        req.put("offset", off);
                    }
                    if (h.has("size")) {
                        if (!(h.opt("size") instanceof Number)) throw new Server.Failure("bad_params", "size must be a number");
                        long sz = h.getLong("size");
                        if (sz < 0) throw new Server.Failure("bad_params", "size must not be negative");
                        req.put("size", sz);
                    }
                    try (DataHelper d = DataHelper.open(req, 120000)) {
                        Ops.reply(out, d.reply);
                        byte[] buf = new byte[1 << 16];
                        for (int n; (n = d.in.read(buf)) > 0;) {
                            out.write(buf, 0, n);
                            bytes += n;
                        }
                        out.flush();
                    }
                } else {
                    if (!(h.opt("size") instanceof Number)) throw new Server.Failure("bad_params", "size must be a number");
                    size = h.getLong("size");
                    if (size < 0) throw new Server.Failure("bad_params", "size must not be negative");
                    req.put("size", size);
                    if (h.has("offset")) {
                        if (!(h.opt("offset") instanceof Number)) throw new Server.Failure("bad_params", "offset must be a number");
                        long off = h.getLong("offset");
                        if (off < 0) throw new Server.Failure("bad_params", "offset must not be negative");
                        req.put("offset", off);
                    }
                    if (h.has("mkdirs")) req.put("mkdirs", h.optBoolean("mkdirs", true));
                    ensureExternalPart(pkg, user, part);
                    try (DataHelper d = DataHelper.open(req, 120000)) {
                        Ops.reply(out, new JSONObject().put("ok", true));
                        byte[] buf = new byte[1 << 16];
                        long left = size;
                        while (left > 0) {
                            int n = in.read(buf, 0, (int) Math.min(buf.length, left));
                            if (n < 0) throw new Server.Failure("bad_params", "closed " + left + " bytes short");
                            d.out.write(buf, 0, n);
                            left -= n;
                            bytes += n;
                        }
                        d.out.flush();
                        JSONObject r = d.next();
                        Ops.reply(out, r.put("ok", true));
                    }
                }
                return;
            }
            JSONArray parts = h.optJSONArray("parts");
            JSONObject req = new JSONObject().put("op", op).put("package", pkg).put("cache", h.optBoolean("cache", false));
            if (user != 0) req.put("user", user);
            if (parts != null) req.put("parts", parts);
            a.put("parts", parts != null ? parts : new JSONArray().put("data").put("user_de").put("keystore"));
            long size = 0;
            if (op.equals("import")) {
                if (!(h.opt("size") instanceof Number)) throw new Server.Failure("bad_params", "size must be a number");
                size = h.getLong("size");
                req.put("size", size);
                if (parts != null) ensureExternal(pkg, user, parts);
            }
            Apps.forceStop(app, pkg, user);
            try (DataHelper d = DataHelper.open(req, 120000)) {
                Ops.reply(out, new JSONObject().put("ok", true));
                byte[] buf = new byte[1 << 16];
                if (op.equals("export")) {
                    for (int n; (n = d.in.read(buf)) > 0;) {
                        out.write(buf, 0, n);
                        bytes += n;
                    }
                    out.flush();
                } else {
                    long left = size;
                    while (left > 0) {
                        int n = in.read(buf, 0, (int) Math.min(buf.length, left));
                        if (n < 0) throw new Server.Failure("bad_params", "closed " + left + " bytes short");
                        d.out.write(buf, 0, n);
                        left -= n;
                        bytes += n;
                    }
                    d.out.flush();
                    JSONObject r = d.next();
                    a.put("entries", r.optInt("entries"));
                    Apps.forceStop(app, pkg, user);
                    Ops.reply(out, r.put("ok", true));
                }
            }
        } catch (Server.Failure f) {
            fail = f;
            if (out != null) {
                try {
                    Ops.reply(out, Ops.refusal(f.code, f.getMessage()));
                } catch (IOException ignored) {
                }
            }
        } catch (IOException | org.json.JSONException e) {
            fail = new Server.Failure("aborted", String.valueOf(e));
            Log.d(App.TAG, "appdata: " + e);
        } finally {
            try {
                a.put("bytes", bytes);
            } catch (org.json.JSONException ignored) {
            }
            if (a.has("op")) audit(a, t0, fail);
        }
    }
}
