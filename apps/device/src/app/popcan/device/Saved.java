package app.popcan.device;

import android.content.ContentResolver;
import android.database.Cursor;
import android.net.LocalSocket;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.SystemClock;
import android.provider.MediaStore;
import android.util.Log;
import android.webkit.MimeTypeMap;
import java.io.BufferedInputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** Says which files apps leave on the shared storage: popcan-storage sees that a file is whole, the media store knows whose it is. */
final class Saved {
    private static final String SOCKET = "popcan.saved";
    private static final int MAX_EVENT = 50, MAX_TYPE = 128, MAX_LOG = 4 << 20;
    private static final long GATHER_MS = 1000, OWN_MS = 600_000, LATER_MS = 5000;
    private static final int TRIES = 14, FINISHED = 200;
    private static final String DOWNLOADS = "com.android.providers.downloads";
    private static final Map<String, Long> own = new ConcurrentHashMap<>();
    private static App app;
    private static SavedFiles files = new SavedFiles();
    private static long said, logged;
    private static boolean gathering;

    private Saved() {}

    static void start(App a) {
        app = a;
        Thread t = new Thread(Saved::listen, "popcan-saved");
        t.setDaemon(true);
        t.start();
    }

    private static File log() {
        return new File(new File(app.getFilesDir(), "saved"), "files");
    }

    static void own(int user, String path) {
        long now = SystemClock.elapsedRealtime();
        own.values().removeIf(at -> now - at > OWN_MS);
        own.put(user + path, now);
    }

    static void ownMoved(int user, String from, String to) {
        if (own.remove(user + from) != null) own(user, to);
    }

    private static void listen() {
        synchronized (Saved.class) {
            try {
                if (log().length() <= MAX_LOG) files = SavedFiles.read(new String(Files.readAllBytes(log().toPath()), StandardCharsets.UTF_8));
            } catch (IOException ignored) {
            }
            said = files.last();
            rewrite();
        }
        for (long pause = 250; ; pause = Math.min(pause * 2, 30_000)) {
            try (LocalSocket s = new LocalSocket()) {
                Sockets.connect(s, SOCKET, 0);
                pause = 250;
                InputStream in = new BufferedInputStream(s.getInputStream(), 1 << 16);
                for (;;) {
                    JSONArray batch = new JSONArray(DataHelper.line(in, DataHelper.MAX_LINE));
                    for (int i = 0; i < batch.length(); i++) take(batch.getJSONObject(i), 1);
                    s.getOutputStream().write(1);
                }
            } catch (IOException | JSONException | RuntimeException e) {
                Log.w(App.TAG, "saved files: " + e);
            }
            SystemClock.sleep(pause);
        }
    }

    private static void take(JSONObject o, int tries) {
        try {
            int user = o.getInt("user");
            String path = o.getString("path"), from = o.optString("from", "");
            if (!from.isEmpty()) {
                synchronized (Saved.class) {
                    keep(files.moved(user, from, path));
                }
                return;
            }
            long size = o.getLong("size"), mtime = o.optLong("mtime");
            if (tries > 1) {
                File now = new File("/storage/emulated/" + user + path);
                size = now.length();
                mtime = now.lastModified();
                if (size == 0) return;
            }
            boolean ours = own.remove(user + path) != null;
            SavedFiles.Row row = ours
                    ? new SavedFiles.Row(user, null, "saved", path, typeOf(path), size, mtime, System.currentTimeMillis(), true)
                    : describe(user, path, size, mtime);
            if (row == null) {
                if (tries < TRIES) Bg.handler().postDelayed(() -> take(o, tries + 1), LATER_MS);
                return;
            }
            synchronized (Saved.class) {
                String line = files.add(row);
                if (line == null) return;
                keep(line);
                gather(GATHER_MS);
            }
        } catch (Exception e) {
            Log.w(App.TAG, "a saved file: " + e);
        }
    }

    /** Null when Android still downloads into the file. */
    private static SavedFiles.Row describe(int user, String path, long size, long mtime) {
        String owner = null, type = null, uri = null, referer = null;
        boolean pending = false, download = false;
        String full = "/storage/emulated/" + user + path;
        String[] row = row(MediaStore.Files.getContentUri("external"), full, MediaStore.MediaColumns.OWNER_PACKAGE_NAME, MediaStore.MediaColumns.MIME_TYPE,
                MediaStore.MediaColumns.IS_PENDING, "is_download");
        if (row != null) {
            owner = row[0];
            type = row[1];
            pending = "1".equals(row[2]);
            download = "1".equals(row[3]);
        }
        if (download) {
            row = row(MediaStore.Downloads.EXTERNAL_CONTENT_URI, full, MediaStore.Downloads.DOWNLOAD_URI, MediaStore.Downloads.REFERER_URI);
            if (row != null) {
                uri = row[0];
                referer = row[1];
            }
        }
        String[] whose = SavedFiles.whose(owner, uri, referer, path);
        if (pending && whose[0].equals("download") && !SavedFiles.CHROMIUM.equals(owner)) return null;
        if (whose[1] == null && !whose[0].equals("print")) {
            JSONArray asked = asked(user, full);
            if (asked != null && asked.optInt(1) != FINISHED) return null;
            if (asked != null) whose = new String[] {"download", asked.isNull(0) ? null : asked.optString(0)};
        }
        if (type == null || type.isEmpty() || type.length() > MAX_TYPE) type = typeOf(path);
        return new SavedFiles.Row(user, whose[1], whose[0], path, type, size, mtime, System.currentTimeMillis(), false);
    }

    private static String[] row(Uri table, String full, String... columns) {
        Bundle q = new Bundle();
        q.putString(ContentResolver.QUERY_ARG_SQL_SELECTION, MediaStore.MediaColumns.DATA + "=?");
        q.putStringArray(ContentResolver.QUERY_ARG_SQL_SELECTION_ARGS, new String[] {full});
        q.putInt(MediaStore.QUERY_ARG_MATCH_PENDING, MediaStore.MATCH_INCLUDE);
        try (Cursor c = app.getContentResolver().query(table, columns, q, null)) {
            if (c == null || !c.moveToFirst()) return null;
            String[] out = new String[columns.length];
            for (int i = 0; i < out.length; i++) out[i] = c.getString(i);
            return out;
        } catch (RuntimeException e) {
            Log.w(App.TAG, "the media store on a saved file: " + e);
            return null;
        }
    }

    /** Who asked Android for a download into the file and how it stands; the media store names a service of its own while one runs and in clone profiles. */
    private static JSONArray asked(int user, String full) {
        try {
            JSONObject q = new JSONObject().put("op", "query").put("package", DOWNLOADS).put("db", "downloads.db").put("maxRows", 1)
                    .put("sql", "SELECT notificationpackage, status FROM downloads WHERE _data='" + full.replace("'", "''") + "' ORDER BY _id DESC LIMIT 1");
            if (user != 0) q.put("user", user);
            JSONArray rows = DataHelper.call(q, 10_000).optJSONArray("rows");
            return rows == null || rows.length() == 0 ? null : rows.getJSONArray(0);
        } catch (Server.Failure | JSONException e) {
            Log.w(App.TAG, "the downloads of user " + user + ": " + e.getMessage());
            return null;
        }
    }

    private static String typeOf(String path) {
        int dot = path.lastIndexOf('.');
        String type = dot < 0 ? null : MimeTypeMap.getSingleton().getMimeTypeFromExtension(path.substring(dot + 1).toLowerCase(Locale.ROOT));
        return type == null ? "application/octet-stream" : type;
    }

    private static void gather(long ms) {
        if (gathering) return;
        gathering = true;
        Bg.handler().postDelayed(Bg.quiet("saved files", Saved::say), ms);
    }

    private static void say() {
        JSONObject data;
        synchronized (Saved.class) {
            gathering = false;
            List<SavedFiles.Row> rows = files.after(said, 0, MAX_EVENT + 1);
            if (rows.isEmpty()) return;
            data = answer(rows, MAX_EVENT);
            said = files.last();
        }
        Server.emit("files.saved", data);
    }

    static synchronized JSONObject recent(JSONObject p) throws Exception {
        long after = p.optLong("after", 0), since = p.optLong("since", 0);
        if (after < 0 || since < 0) throw new Server.Failure("bad_params", "after and since must not be negative");
        int limit = Limits.limit(p);
        return answer(files.after(after, since, limit + 1), limit);
    }

    private static JSONObject answer(List<SavedFiles.Row> rows, int limit) {
        try {
            JSONArray out = new JSONArray();
            for (int i = 0; i < rows.size() && i < limit; i++) {
                SavedFiles.Row r = rows.get(i);
                JSONObject o = new JSONObject().put("id", r.id).put("kind", r.kind).put("path", r.path).put("type", r.type).put("size", r.size).put("time", r.time);
                if (r.user != 0) o.put("user", r.user);
                if (r.pkg != null) o.put("package", r.pkg);
                if (r.own) o.put("own", true);
                out.put(o);
            }
            JSONObject o = new JSONObject().put("files", out).put("last", files.last());
            return rows.size() > limit ? o.put("more", true) : o;
        } catch (JSONException e) {
            throw new IllegalStateException(e);
        }
    }

    private static void keep(String line) {
        if (line == null) return;
        byte[] b = line.getBytes(StandardCharsets.UTF_8);
        if (logged + b.length > MAX_LOG / 2) {
            rewrite();
            return;
        }
        try (FileOutputStream out = new FileOutputStream(log(), true)) {
            out.write(b);
            logged += b.length;
        } catch (IOException e) {
            Log.w(App.TAG, "saved files: " + e);
        }
    }

    private static void rewrite() {
        File f = log(), tmp = new File(f.getPath() + ".tmp");
        byte[] b = files.text(System.currentTimeMillis()).getBytes(StandardCharsets.UTF_8);
        if (!f.getParentFile().isDirectory() && !f.getParentFile().mkdirs()) Log.w(App.TAG, "saved files: no folder for the list");
        try (FileOutputStream out = new FileOutputStream(tmp)) {
            out.write(b);
            out.getFD().sync();
        } catch (IOException e) {
            Log.w(App.TAG, "saved files: " + e);
            return;
        }
        if (tmp.renameTo(f)) logged = b.length;
    }
}
