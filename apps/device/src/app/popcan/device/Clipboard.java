package app.popcan.device;

import android.content.ClipData;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.content.Context;
import android.os.PersistableBundle;
import android.os.SystemClock;
import android.util.Log;
import org.json.JSONArray;
import org.json.JSONObject;

final class Clipboard {
    static final int MAX_CHARS = 128 * 1024;
    private static final long ECHO_MS = 5000;

    private static Context ctx;
    private static ClipboardManager cm;
    private static String lastText;
    private static String lastHtml;
    private static long lastSetAt;
    private static String lastEvent;
    private static long lastEventAt;

    private Clipboard() {}

    static void start(Context c) {
        ctx = c.getApplicationContext();
        cm = ctx.getSystemService(ClipboardManager.class);
        cm.addPrimaryClipChangedListener(() -> {
            try {
                JSONObject clip = read(cm, 0);
                String key = clip.toString();
                long now = SystemClock.elapsedRealtime();
                synchronized (Clipboard.class) {
                    if (key.equals(lastEvent) && now - lastEventAt < ECHO_MS) return;
                    lastEvent = key;
                    lastEventAt = now;
                }
                Server.emit("clipboard.changed", clip);
            } catch (Exception e) {
                Log.w(App.TAG, "clipboard: " + e);
            }
        });
    }

    static JSONObject get(JSONObject p) throws Exception {
        int user = Apps.user(p);
        return read(manager(user), user);
    }

    private static ClipboardManager manager(int user) throws Exception {
        if (user == 0) return cm;
        Profiles.require(ctx, user);
        Context uc = (Context) Context.class.getMethod("createContextAsUser", android.os.UserHandle.class, int.class)
                .invoke(ctx, Profiles.of(user), 0);
        ClipboardManager m = uc.getSystemService(ClipboardManager.class);
        if (m == null) throw new Server.Failure("unavailable", "clipboard unavailable for user " + user);
        return m;
    }

    private static synchronized JSONObject read(ClipboardManager m, int user) throws Exception {
        ClipData clip = m.getPrimaryClip();
        JSONObject r = new JSONObject();
        if (user != 0) r.put("user", user);
        if (clip == null || clip.getItemCount() == 0) return r.put("empty", true);
        r.put("empty", false);
        ClipDescription d = clip.getDescription();
        JSONArray types = new JSONArray();
        for (int i = 0; i < d.getMimeTypeCount(); i++) types.put(d.getMimeType(i));
        r.put("mimeTypes", types);
        if (d.getLabel() != null) r.put("label", cap(d.getLabel().toString(), Limits.ID));
        PersistableBundle extras = d.getExtras();
        if (extras != null && extras.getBoolean(ClipDescription.EXTRA_IS_SENSITIVE)) r.put("sensitive", true);
        ClipData.Item item = clip.getItemAt(0);
        String text = item.getText() != null ? item.getText().toString() : null;
        String html = item.getHtmlText();
        boolean truncated = false;
        if (text != null) {
            truncated = text.length() > MAX_CHARS;
            r.put("text", cap(text, MAX_CHARS));
        }
        if (html != null) {
            truncated |= html.length() > MAX_CHARS;
            r.put("html", cap(html, MAX_CHARS));
        }
        if (item.getUri() != null) r.put("uri", cap(item.getUri().toString(), Limits.TEXT));
        if (truncated) r.put("truncated", true);
        if (clip.getItemCount() > 1) r.put("items", clip.getItemCount());
        boolean echo = SystemClock.elapsedRealtime() - lastSetAt < ECHO_MS && java.util.Objects.equals(text, lastText) && java.util.Objects.equals(html, lastHtml);
        r.put("source", echo ? "set" : "device");
        return r;
    }

    private static String cap(String s, int max) {
        return s.length() > max ? s.substring(0, max) : s;
    }

    private static String string(JSONObject p, String key) throws Server.Failure {
        Object v = p.opt(key);
        if (!(v instanceof String)) throw new Server.Failure("bad_params", key + " must be a string");
        String s = (String) v;
        if (s.length() > MAX_CHARS || s.indexOf('\0') >= 0) throw new Server.Failure("bad_params", key + " is longer than " + MAX_CHARS + " characters or holds NUL");
        return s;
    }

    static JSONObject set(JSONObject p) throws Exception {
        int user = Apps.user(p);
        ClipboardManager m = manager(user);
        String text = string(p, "text");
        String html = p.has("html") ? string(p, "html") : null;
        String label = p.has("label") ? Limits.text(p, "label") : "Popcan";
        ClipData clip = html != null ? ClipData.newHtmlText(label, text, html) : ClipData.newPlainText(label, text);
        if (p.optBoolean("sensitive")) {
            PersistableBundle extras = new PersistableBundle();
            extras.putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true);
            clip.getDescription().setExtras(extras);
        }
        synchronized (Clipboard.class) {
            lastText = text;
            lastHtml = html;
            lastSetAt = SystemClock.elapsedRealtime();
        }
        m.setPrimaryClip(clip);
        return read(m, user);
    }

    static JSONObject clear(JSONObject p) throws Exception {
        int user = Apps.user(p);
        ClipboardManager m = manager(user);
        synchronized (Clipboard.class) {
            lastSetAt = 0;
        }
        m.clearPrimaryClip();
        JSONObject r = new JSONObject().put("empty", true);
        if (user != 0) r.put("user", user);
        return r;
    }
}
