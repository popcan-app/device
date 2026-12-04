package app.popcan.device;

import android.app.Activity;
import android.content.ClipData;
import android.content.Context;
import android.content.Intent;
import android.database.Cursor;
import android.net.MailTo;
import android.net.Uri;
import android.provider.OpenableColumns;
import android.util.Base64;
import android.util.Log;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.file.Files;
import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;
import org.json.JSONArray;
import org.json.JSONObject;

final class Compose {
    static final long WAIT_MS = 5 * 60 * 1000;
    private static final long KEEP_MS = 10 * 60 * 1000;
    private static final int MAX_ATTACHMENTS = 10;
    private static final long MAX_ATTACHMENT = 16L * 1024 * 1024;
    private static final long MAX_TOTAL = 32L * 1024 * 1024;
    private static final int MAX_FIELD = 64 * 1024;

    static final class Request {
        final String id = UUID.randomUUID().toString();
        final long created = System.currentTimeMillis();
        final JSONObject data = new JSONObject();
        final List<File> files = new ArrayList<>();
        volatile ComposeActivity waiting;
    }

    private static final Map<String, Request> requests = new ConcurrentHashMap<>();

    private Compose() {}

    static Request create(Context c, Intent i, String caller, boolean forResult) {
        sweep(c);
        Request r = new Request();
        try {
            describe(c, i, r, caller, forResult);
        } catch (Exception e) {
            Log.w(App.TAG, "compose", e);
        }
        requests.put(r.id, r);
        return r;
    }

    static void finished(Context c, Request r, boolean answered) {
        if (requests.remove(r.id) == null) return;
        drop(r);
        if (!answered) event("compose.cancel", obj("requestId", r.id));
    }

    private static void describe(Context c, Intent i, Request r, String caller, boolean forResult) throws Exception {
        JSONObject d = r.data;
        Uri uri = i.getData();
        String scheme = uri == null ? "" : String.valueOf(uri.getScheme()).toLowerCase();
        String action = String.valueOf(i.getAction());
        d.put("requestId", r.id);
        d.put("action", action);
        if (uri != null) d.put("uri", cut(uri.toString()));
        if (caller != null) d.put("caller", caller);
        d.put("forResult", forResult);
        Set<String> to = new LinkedHashSet<>(), cc = new LinkedHashSet<>(), bcc = new LinkedHashSet<>();
        String subject = null, body = null;
        switch (scheme) {
            case "mailto": {
                d.put("kind", "email");
                if (MailTo.isMailTo(uri.toString())) {
                    MailTo m = MailTo.parse(uri.toString());
                    split(m.getTo(), to);
                    split(m.getCc(), cc);
                    split(m.getHeaders().get("bcc"), bcc);
                    subject = m.getSubject();
                    body = m.getBody();
                }
                break;
            }
            case "sms":
            case "smsto":
            case "mms":
            case "mmsto": {
                d.put("kind", "sms");
                String ssp = uri.getSchemeSpecificPart();
                int q = ssp == null ? -1 : ssp.indexOf('?');
                split(q >= 0 ? ssp.substring(0, q) : ssp, to);
                if (q >= 0) {
                    for (String kv : ssp.substring(q + 1).split("&")) {
                        if (kv.startsWith("body=")) body = Uri.decode(kv.substring(5));
                    }
                }
                break;
            }
            case "tel":
                d.put("kind", "dial");
                d.put("number", cut(uri.getSchemeSpecificPart()));
                break;
            default:
                d.put("kind", Intent.ACTION_DIAL.equals(action) ? "dial" : "email");
        }
        add(to, i.getStringArrayExtra(Intent.EXTRA_EMAIL));
        add(cc, i.getStringArrayExtra(Intent.EXTRA_CC));
        add(bcc, i.getStringArrayExtra(Intent.EXTRA_BCC));
        split(i.getStringExtra("address"), to);
        if (subject == null) subject = string(i.getCharSequenceExtra(Intent.EXTRA_SUBJECT));
        String text = string(i.getCharSequenceExtra(Intent.EXTRA_TEXT));
        if (text == null) text = i.getStringExtra("sms_body");
        if (text != null) body = body == null ? text : body + "\n" + text;
        String html = i.getStringExtra(Intent.EXTRA_HTML_TEXT);
        if (!"dial".equals(d.getString("kind"))) {
            d.put("to", array(to));
            if (!cc.isEmpty()) d.put("cc", array(cc));
            if (!bcc.isEmpty()) d.put("bcc", array(bcc));
            if (subject != null) d.put("subject", cut(subject));
            if (body != null) d.put("body", cut(body));
            if (html != null) d.put("html", cut(html));
            d.put("attachments", attachments(c, i, r));
        }
    }

    private static JSONArray attachments(Context c, Intent i, Request r) throws Exception {
        Set<Uri> uris = new LinkedHashSet<>();
        Object stream = i.getExtras() == null ? null : i.getExtras().get(Intent.EXTRA_STREAM);
        if (stream instanceof Uri) uris.add((Uri) stream);
        if (stream instanceof ArrayList) {
            for (Object o : (ArrayList<?>) stream) if (o instanceof Uri) uris.add((Uri) o);
        }
        ClipData clip = i.getClipData();
        if (clip != null) {
            for (int k = 0; k < clip.getItemCount(); k++) {
                Uri u = clip.getItemAt(k).getUri();
                if (u != null) uris.add(u);
            }
        }
        JSONArray out = new JSONArray();
        File dir = new File(c.getCacheDir(), "compose/" + r.id);
        long total = 0;
        for (Uri u : uris) {
            JSONObject a = new JSONObject().put("index", out.length());
            String type = c.getContentResolver().getType(u);
            if (type != null) a.put("type", type);
            try (Cursor cur = c.getContentResolver().query(u, new String[] {OpenableColumns.DISPLAY_NAME}, null, null, null)) {
                if (cur != null && cur.moveToFirst() && !cur.isNull(0)) a.put("name", cut(cur.getString(0)));
            } catch (RuntimeException e) {
                Log.w(App.TAG, "compose name " + e);
            }
            if (out.length() >= MAX_ATTACHMENTS) {
                a.put("skipped", "too_many");
            } else {
                long n = copy(c, u, dir, out.length(), Math.min(MAX_ATTACHMENT, MAX_TOTAL - total));
                if (n < 0) a.put("skipped", n == -1 ? "too_large" : "unreadable");
                else {
                    total += n;
                    a.put("size", n);
                }
            }
            r.files.add(a.has("skipped") ? null : new File(dir, String.valueOf(out.length())));
            out.put(a);
        }
        return out;
    }

    private static long copy(Context c, Uri u, File dir, int index, long max) {
        File f = new File(dir, String.valueOf(index));
        dir.mkdirs();
        long n = 0;
        try (InputStream in = c.getContentResolver().openInputStream(u); OutputStream out = new FileOutputStream(f)) {
            if (in == null) return -2;
            byte[] buf = new byte[64 * 1024];
            for (int k; (k = in.read(buf)) > 0; ) {
                n += k;
                if (n > max) {
                    f.delete();
                    return -1;
                }
                out.write(buf, 0, k);
            }
            return n;
        } catch (IOException | RuntimeException e) {
            Log.w(App.TAG, "compose attachment " + e);
            f.delete();
            return -2;
        }
    }

    static JSONObject list() throws Exception {
        JSONArray out = new JSONArray();
        for (Request r : requests.values()) out.put(r.data);
        return new JSONObject().put("requests", out);
    }

    static JSONObject attachment(JSONObject p) throws Exception {
        Request r = requests.get(Limits.id(p, "requestId"));
        if (r == null) throw new Server.Failure("not_found", "no compose request");
        int index = p.optInt("index", -1);
        if (index < 0 || index >= r.files.size() || r.files.get(index) == null) {
            throw new Server.Failure("not_found", "no attachment " + index);
        }
        byte[] b = Files.readAllBytes(r.files.get(index).toPath());
        return new JSONObject().put("requestId", r.id).put("index", index).put("size", b.length)
                .put("data", Base64.encodeToString(b, Base64.NO_WRAP));
    }

    static JSONObject respond(JSONObject p) throws Exception {
        Request r = requests.get(Limits.id(p, "requestId"));
        if (r == null) throw new Server.Failure("nothing_pending", "no compose request");
        String result = p.optString("result", "sent");
        if (!result.equals("sent") && !result.equals("cancelled")) {
            throw new Server.Failure("bad_params", "result is sent or cancelled");
        }
        ComposeActivity a = r.waiting;
        if (a != null) a.answer(result.equals("sent") ? Activity.RESULT_OK : Activity.RESULT_CANCELED);
        if (requests.remove(r.id) != null) drop(r);
        return new JSONObject().put("answered", a != null);
    }

    private static void sweep(Context c) {
        long now = System.currentTimeMillis();
        for (Request r : requests.values()) {
            if (r.waiting == null && now - r.created > KEEP_MS && requests.remove(r.id) != null) drop(r);
        }
        File root = new File(c.getCacheDir(), "compose");
        File[] dirs = root.listFiles();
        if (dirs == null) return;
        for (File d : dirs) {
            if (!requests.containsKey(d.getName())) delete(d);
        }
    }

    private static void drop(Request r) {
        for (File f : r.files) {
            if (f != null) delete(f.getParentFile());
        }
    }

    private static void delete(File f) {
        if (f == null) return;
        File[] kids = f.listFiles();
        if (kids != null) for (File k : kids) delete(k);
        f.delete();
    }

    static void event(String name, JSONObject data) {
        App a = App.instance;
        if (a != null && a.server != null) a.server.event(name, data);
    }

    private static JSONObject obj(String k, Object v) {
        try {
            return new JSONObject().put(k, v);
        } catch (Exception e) {
            return new JSONObject();
        }
    }

    private static void split(String s, Set<String> out) {
        if (s == null) return;
        for (String part : Uri.decode(s).split("[,;]")) {
            String t = part.trim();
            if (!t.isEmpty() && out.size() < Limits.LIST) out.add(cut(t));
        }
    }

    private static void add(Set<String> out, String[] values) {
        if (values == null) return;
        for (String v : values) split(v, out);
    }

    private static JSONArray array(Set<String> s) {
        JSONArray a = new JSONArray();
        for (String v : s) a.put(v);
        return a;
    }

    private static String string(CharSequence s) {
        return s == null ? null : s.toString();
    }

    private static String cut(String s) {
        return s == null || s.length() <= MAX_FIELD ? s : s.substring(0, MAX_FIELD);
    }
}
