package app.popcan.device;

import android.content.Context;
import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.os.Handler;
import android.os.Process;
import android.util.Log;
import java.io.BufferedInputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.regex.Pattern;
import org.json.JSONArray;
import org.json.JSONObject;

final class Uploads {
    static final String SOCKET = "popcan.packages";
    static final long MAX_SIZE = 4L << 30;
    static final int MAX_UPLOADS = 16;
    static final long RESERVE = 512L << 20;
    static final long EXPIRE_MS = 30 * 60 * 1000;
    private static final int IDLE_MS = 60 * 1000;
    private static final int MAX_NAME = 256;
    private static final Pattern ID = Pattern.compile("[A-Za-z0-9._-]{1,64}");

    static final class Upload {
        final String id;
        final String name;
        final long size;
        final File file;
        boolean complete;
        boolean busy;
        long touched;

        Upload(String id, String name, long size, File file) {
            this.id = id;
            this.name = name;
            this.size = size;
            this.file = file;
        }
    }

    private static final Map<String, Upload> uploads = new LinkedHashMap<>();
    private static final long SWEEP_MS = 60_000L;
    private static final Runnable SWEEP = Bg.quiet("uploads", Uploads::sweep);
    private static File dir;

    private Uploads() {}

    static void start(Context c) {
        dir = new File(c.createDeviceProtectedStorageContext().getFilesDir(), "uploads");
        Packages.delete(dir);
        if (!dir.mkdirs()) Log.w(App.TAG, "uploads: no directory");
        Thread t = new Thread(Uploads::serve, "popcan-packages-in");
        t.setDaemon(true);
        t.start();
    }

    static File dir() {
        return dir;
    }

    static List<Upload> acquire(List<String> ids) throws Server.Failure {
        synchronized (uploads) {
            List<Upload> out = new ArrayList<>();
            for (String id : ids) {
                Upload u = uploads.get(id);
                if (u == null || !u.complete) throw new Server.Failure("not_found", "no finished upload " + id);
                if (u.busy || out.contains(u)) throw new Server.Failure("busy", "upload " + id + " is in use");
                out.add(u);
            }
            for (Upload u : out) u.busy = true;
            return out;
        }
    }

    static void release(List<Upload> list, boolean drop) {
        synchronized (uploads) {
            long now = System.currentTimeMillis();
            for (Upload u : list) {
                u.busy = false;
                u.touched = now;
                if (drop && uploads.get(u.id) == u) {
                    uploads.remove(u.id);
                    u.file.delete();
                }
            }
            scheduleSweepLocked();
        }
    }

    static JSONObject list() throws Exception {
        JSONArray a = new JSONArray();
        synchronized (uploads) {
            for (Upload u : uploads.values()) {
                JSONObject o = new JSONObject().put("id", u.id).put("size", u.size).put("complete", u.complete).put("busy", u.busy);
                if (!u.name.isEmpty()) o.put("name", u.name);
                if (u.complete) o.put("expiresAt", u.touched + EXPIRE_MS);
                a.put(o);
            }
        }
        return new JSONObject().put("uploads", a);
    }

    static JSONObject discard(JSONObject p) throws Exception {
        String id = Limits.id(p, "upload");
        synchronized (uploads) {
            Upload u = uploads.get(id);
            if (u == null || !u.complete) throw new Server.Failure("not_found", "no finished upload " + id);
            if (u.busy) throw new Server.Failure("busy", "upload " + id + " is in use");
            uploads.remove(id);
            u.file.delete();
            scheduleSweepLocked();
        }
        return new JSONObject().put("upload", id);
    }

    private static void scheduleSweepLocked() {
        Handler h = Bg.handler();
        h.removeCallbacks(SWEEP);
        long now = System.currentTimeMillis();
        long delay = -1L;
        for (Upload u : uploads.values()) {
            if (!u.complete) continue;
            long wait = u.busy ? SWEEP_MS : Math.max(1_000L, (u.touched + EXPIRE_MS) - now);
            if (delay < 0 || wait < delay) delay = wait;
        }
        if (delay >= 0) h.postDelayed(SWEEP, delay);
    }

    private static void sweep() {
        long now = System.currentTimeMillis();
        synchronized (uploads) {
            uploads.values().removeIf(u -> {
                if (!u.complete || u.busy || now - u.touched < EXPIRE_MS) return false;
                u.file.delete();
                return true;
            });
            scheduleSweepLocked();
        }
    }

    private static void serve() {
        LocalServerSocket server = Sockets.listen(SOCKET);
        for (;;) {
            try {
                LocalSocket s = server.accept();
                int uid = s.getPeerCredentials().getUid();
                if (uid != 0 && uid != Process.SHELL_UID && uid != Process.SYSTEM_UID) {
                    s.close();
                    continue;
                }
                Thread t = new Thread(() -> receive(s), "popcan-packages-upload");
                t.setDaemon(true);
                t.start();
            } catch (IOException e) {
                Log.w(App.TAG, "accept @" + SOCKET, e);
            }
        }
    }

    private static void receive(LocalSocket s) {
        Upload u = null;
        boolean done = false;
        try {
            s.setSoTimeout(IDLE_MS);
            InputStream in = new BufferedInputStream(s.getInputStream(), 1 << 16);
            OutputStream out = s.getOutputStream();
            try {
                JSONObject h = new JSONObject(Camera.line(in));
                String op = h.optString("op", "upload");
                if (op.equals("export")) {
                    Export.send(App.instance, out, h);
                    return;
                }
                if (!op.equals("upload")) throw new Server.Failure("bad_params", "op must be upload or export");
                u = reserve(h);
            } catch (Server.Failure f) {
                reply(out, refusal(f.code, f.getMessage()));
                return;
            } catch (org.json.JSONException e) {
                reply(out, refusal("bad_params", "the header is not a JSON object"));
                return;
            }
            reply(out, new JSONObject().put("ok", true));
            MessageDigest sha = MessageDigest.getInstance("SHA-256");
            byte[] buf = new byte[1 << 20];
            long left = u.size;
            try (FileOutputStream f = new FileOutputStream(u.file)) {
                while (left > 0) {
                    int n = in.read(buf, 0, (int) Math.min(buf.length, left));
                    if (n < 0) break;
                    f.write(buf, 0, n);
                    sha.update(buf, 0, n);
                    left -= n;
                }
                f.getFD().sync();
            }
            if (left > 0) {
                reply(out, refusal("bad_params", "closed " + left + " bytes short"));
                return;
            }
            synchronized (uploads) {
                u.complete = true;
                u.touched = System.currentTimeMillis();
                scheduleSweepLocked();
            }
            done = true;
            reply(out, new JSONObject().put("ok", true).put("id", u.id).put("size", u.size).put("sha256", hex(sha.digest())));
        } catch (Exception e) {
            Log.d(App.TAG, "upload: " + e);
        } finally {
            if (u != null && !done) {
                synchronized (uploads) {
                    if (uploads.get(u.id) == u) uploads.remove(u.id);
                }
                u.file.delete();
            }
            try {
                s.close();
            } catch (IOException ignored) {
            }
        }
    }

    private static Upload reserve(JSONObject h) throws Exception {
        String id = h.optString("id", "");
        if (!ID.matcher(id).matches()) throw new Server.Failure("bad_params", "id must match [A-Za-z0-9._-]{1,64}");
        String name = h.optString("name", "");
        if (name.length() > MAX_NAME || name.indexOf('\0') >= 0) throw new Server.Failure("bad_params", "name is too long");
        if (!(h.opt("size") instanceof Number)) throw new Server.Failure("bad_params", "size must be a number");
        long size = h.getLong("size");
        if (size <= 0 || size > MAX_SIZE) throw new Server.Failure("bad_params", "size must be 1 to " + MAX_SIZE + " bytes");
        synchronized (uploads) {
            Upload old = uploads.get(id);
            if (old != null && (!old.complete || old.busy)) throw new Server.Failure("busy", "upload " + id + " is in use");
            long pending = 0;
            int count = 0;
            for (Upload u : uploads.values()) {
                if (u == old) continue;
                count++;
                if (!u.complete) pending += u.size;
            }
            if (count >= MAX_UPLOADS) throw new Server.Failure("busy", "at most " + MAX_UPLOADS + " uploads");
            long free = dir.getUsableSpace() + (old != null ? old.size : 0);
            if (free < size + pending + RESERVE) throw new Server.Failure("storage", "not enough free space for " + size + " bytes");
            if (old != null) {
                uploads.remove(id);
                old.file.delete();
            }
            Upload u = new Upload(id, name, size, new File(dir, UUID.randomUUID() + ".upload"));
            uploads.put(id, u);
            return u;
        }
    }

    private static JSONObject refusal(String code, String message) throws Exception {
        return new JSONObject().put("ok", false).put("error", new JSONObject().put("code", code).put("message", message));
    }

    private static void reply(OutputStream out, JSONObject o) throws IOException {
        out.write((o + "\n").getBytes(StandardCharsets.UTF_8));
        out.flush();
    }

    static String hex(byte[] b) {
        StringBuilder sb = new StringBuilder(b.length * 2);
        for (byte x : b) sb.append(String.format("%02x", x & 0xff));
        return sb.toString();
    }
}
