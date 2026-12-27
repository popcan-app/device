package app.popcan.device;

import android.content.Context;
import android.content.SharedPreferences;
import android.os.SystemClock;
import android.util.Log;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.concurrent.ConcurrentHashMap;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** The sessions of the browser: one shared by every display, and separate ones with a profile of Chromium each. */
final class Sessions {
    private static final String PROFILES = "/app_chrome", CACHES = "/cache", LOCAL_STATE = PROFILES + "/Local State";
    private static final int MAX_STATE = 16 << 20, CALL_MS = 30_000, DELETE_MS = 120_000, MAX_NAMES = 100, WINDOWS_GONE_MS = 5000;
    private static final Object managing = new Object();
    private static final Set<String> emptied = ConcurrentHashMap.newKeySet();
    private static SessionNames names;

    private Sessions() {}

    static JSONObject call(App app, String method, JSONObject p) throws Exception {
        synchronized (managing) {
            switch (method) {
                case "browser.sessions.list":
                    return list(app);
                case "browser.sessions.clear":
                    return clear(app, p);
                default:
                    return remove(app, p);
            }
        }
    }

    static void start(Context c) {
        sweepSoon(c);
    }

    private static SharedPreferences prefs(Context c) {
        return c.getSharedPreferences("sessions", Context.MODE_PRIVATE);
    }

    private static SessionNames names(Context c) {
        if (names == null) {
            Map<String, String> moved = new HashMap<>();
            Set<String> removed = Set.of();
            SharedPreferences p = prefs(c);
            for (Map.Entry<String, ?> e : p.getAll().entrySet()) {
                if (e.getKey().startsWith("/") && e.getValue() instanceof String) moved.put(e.getKey().substring(1), (String) e.getValue());
            }
            removed = p.getStringSet("removed", removed);
            names = new SessionNames(moved, removed);
        }
        return names;
    }

    private static void save(Context c) {
        SharedPreferences.Editor e = prefs(c).edit().clear().putStringSet("removed", names.removed());
        for (Map.Entry<String, String> m : names.moved().entrySet()) e.putString("/" + m.getKey(), m.getValue());
        e.commit();
    }

    /** The profile to open a session in, made when there is none. */
    static synchronized String slot(Context c, String session) {
        SessionNames n = names(c);
        String slot = n.slot(session);
        if (slot != null) return slot;
        slot = n.slot(session, () -> "r_" + Long.toHexString(new SecureRandom().nextLong()));
        save(c);
        return slot;
    }

    static synchronized String existing(Context c, String session) {
        return names(c).slot(session);
    }

    static synchronized String name(Context c, String slot) {
        return names(c).name(slot);
    }

    private static synchronized Set<String> removed(Context c) {
        return names(c).removed();
    }

    static String asked(JSONObject p) throws Server.Failure {
        if (!p.has("session") || p.isNull("session")) return "";
        Object v = p.opt("session");
        if (!(v instanceof String)) throw new Server.Failure("bad_params", "session must be a string");
        String s = (String) v;
        if (!s.isEmpty() && !SessionNames.valid(s)) {
            throw new Server.Failure("bad_params", "session: 1 to 32 ASCII letters, digits, - or _, and not display_*");
        }
        return s;
    }

    private static JSONObject request(String op) throws JSONException {
        return new JSONObject().put("op", op).put("package", Browser.CHROMIUM);
    }

    /** Disk of each profile that has a folder, by slot; a removed one is among them until its files are gone. */
    private static Map<String, Long> profiles() throws Exception {
        Map<String, Long> out = new TreeMap<>();
        for (String at : new String[] {PROFILES, CACHES}) {
            JSONArray l;
            try {
                l = DataHelper.call(request("usage").put("path", at), DELETE_MS).optJSONArray("entries");
            } catch (Server.Failure f) {
                if (f.code.equals("not_found")) continue;
                throw f;
            }
            for (int i = 0; l != null && i < l.length(); i++) {
                String folder = l.getJSONObject(i).getString("name");
                if (folder.startsWith(SessionNames.FOLDER)) out.merge(folder.substring(SessionNames.FOLDER.length()), l.getJSONObject(i).getLong("size"), Long::sum);
            }
        }
        return out;
    }

    private static JSONObject list(App app) throws Exception {
        Map<String, Long> bytes = profiles();
        bytes.putIfAbsent(SessionNames.SHARED, 0L);
        Map<String, JSONArray> pages = new HashMap<>();
        JSONArray open = new JSONArray();
        try {
            open = Web.pages(app, new JSONObject()).getJSONArray("pages");
        } catch (Server.Failure f) {
            Log.w(App.TAG, "browser sessions: " + f.getMessage());
        }
        for (int i = 0; i < open.length(); i++) {
            JSONObject o = open.getJSONObject(i);
            if (!Browser.CHROMIUM.equals(o.optString("package"))) continue;
            JSONObject page = new JSONObject().put("id", o.getString("page")).put("url", o.optString("url")).put("title", o.optString("title"));
            if (o.has("display")) page.put("display", o.getInt("display"));
            pages.computeIfAbsent(o.optString("session"), k -> new JSONArray()).put(page);
        }
        JSONObject shared = null;
        List<JSONObject> others = new ArrayList<>();
        for (Map.Entry<String, Long> e : bytes.entrySet()) {
            String name = name(app, e.getKey());
            if (name == null) continue;
            JSONArray of = pages.getOrDefault(name, new JSONArray());
            JSONObject s = new JSONObject().put("name", name).put("bytes", e.getValue()).put("pages", of)
                    .put("sites", new JSONArray(SessionNames.sites(hosts(e.getKey()))));
            if (name.isEmpty()) shared = s;
            else others.add(s);
        }
        JSONArray out = new JSONArray().put(shared);
        for (JSONObject s : others) out.put(s);
        return new Server.Rows(out);
    }

    private static List<String> hosts(String slot) throws Exception {
        try {
            return strings(Web.forward("session.sites", new JSONObject().put("slot", slot)).optJSONArray("hosts"));
        } catch (Server.Failure f) {
            if (!f.code.equals("not_found") && !f.code.equals("unavailable")) Log.w(App.TAG, "sites of a browser session: " + f.getMessage());
        }
        for (String file : new String[] {"/Cookies", "/Network/Cookies"}) {
            List<String> l = rows(slot, file, "SELECT DISTINCT host_key FROM cookies");
            if (l != null) return l;
        }
        return Collections.emptyList();
    }

    private static List<String> visited(String slot, String site) throws Exception {
        String sql = "SELECT DISTINCT substr(u,1,instr(u||'/','/')-1) AS h FROM (SELECT substr(url,instr(url,'://')+3) AS u FROM urls WHERE url LIKE 'http%')";
        if (!site.isEmpty()) sql += " WHERE h LIKE '%" + site + "%'";
        List<String> l = rows(slot, "/History", sql);
        return l == null ? Collections.emptyList() : l;
    }

    private static List<String> rows(String slot, String file, String sql) throws Exception {
        JSONObject q = request("query").put("db", "data" + PROFILES + "/" + SessionNames.FOLDER + slot + file).put("sql", sql).put("maxRows", 2000);
        JSONArray rows;
        try {
            rows = DataHelper.call(q, CALL_MS).optJSONArray("rows");
        } catch (Server.Failure f) {
            if (!f.code.equals("not_found")) Log.w(App.TAG, "browser session " + file + ": " + f.getMessage());
            return null;
        }
        List<String> out = new ArrayList<>();
        for (int i = 0; rows != null && i < rows.length(); i++) out.add(rows.getJSONArray(i).optString(0));
        return out;
    }

    private static List<String> strings(JSONArray a) {
        List<String> out = new ArrayList<>();
        for (int i = 0; a != null && i < a.length(); i++) out.add(a.optString(i));
        return out;
    }

    private static String named(JSONObject p) throws Server.Failure {
        Object v = p.opt("name");
        if (!(v instanceof String) || !((String) v).isEmpty() && !SessionNames.known((String) v) || v.equals(SessionNames.SHARED)) {
            throw new Server.Failure("bad_params", "name: a session of browser.sessions.list, empty for the shared one");
        }
        return (String) v;
    }

    private static JSONObject clear(App app, JSONObject p) throws Exception {
        String name = named(p), site = "";
        if (p.has("site") && !p.isNull("site")) {
            site = Limits.text(p, "site").toLowerCase(Locale.ROOT).replaceFirst(":[0-9]{1,5}$", "");
            if (!site.matches("[a-z0-9.-]{1,253}")) throw new Server.Failure("bad_params", "site: a host name");
        }
        String slot = existing(app, name);
        if (slot == null || !name.isEmpty() && !profiles().containsKey(slot)) throw new Server.Failure("not_found", "no session " + name);
        JSONObject q = new JSONObject().put("slot", slot).put("hosts", Web.deletes(app) ? new JSONArray() : new JSONArray(visited(slot, site))).put("timeoutMs", CALL_MS);
        if (!site.isEmpty()) q.put("site", site);
        JSONObject r;
        if (!QuietWindow.has(name) && QuietWindow.hasPage(slot)) {
            r = Web.forward("session.clear", q);
        } else {
            try (QuietWindow.Use w = QuietWindow.open(app, name)) {
                r = Web.forward("session.clear", q);
            }
        }
        return new JSONObject().put("cookies", r.optInt("cookies"));
    }

    private static JSONObject remove(App app, JSONObject p) throws Exception {
        JSONArray a = p.optJSONArray("names");
        if (a == null || a.length() > MAX_NAMES) throw new Server.Failure("bad_params", "names: a list of at most " + MAX_NAMES + " sessions");
        Set<String> want = new LinkedHashSet<>();
        for (int i = 0; i < a.length(); i++) {
            Object n = a.opt(i);
            if (!(n instanceof String) || !SessionNames.known((String) n) || n.equals(SessionNames.SHARED)) {
                throw new Server.Failure("bad_params", "names: sessions of browser.sessions.list, never the shared one");
            }
            want.add((String) n);
        }
        Set<String> there = profiles().keySet();
        for (String name : want) {
            String slot = existing(app, name);
            if (slot == null || !there.contains(slot)) continue;
            try {
                Web.forward("session.close", new JSONObject().put("slot", slot));
            } catch (Server.Failure f) {
                Log.i(App.TAG, "closing a browser session: " + f.getMessage());
            }
            QuietWindow.drop(app, name);
            Browser.retire(app, slot, () -> {
                synchronized (Sessions.class) {
                    names(app).remove(slot);
                    save(app);
                }
            });
        }
        sweep(app, WINDOWS_GONE_MS);
        if (!removed(app).isEmpty()) Log.i(App.TAG, "browser sessions removed, their files go when Chromium stops: " + removed(app).size());
        return new Server.Rows(new JSONArray(want));
    }

    static void sweepSoon(Context c) {
        Bg.handler().post(Bg.quiet("browser sessions", () -> sweep(c)));
    }

    static void sweep(Context c) {
        sweep(c, 0);
    }

    /** Chromium keeps its profiles open while it runs: it empties those of removed sessions itself, and their files go when it stops. */
    private static void sweep(Context c, int patience) {
        if (removed(c).isEmpty()) return;
        try {
            Browser.whileStopped(c, () -> delete(c));
        } catch (RuntimeException e) {
            Log.w(App.TAG, "removed browser sessions wait for Chromium: " + e.getMessage());
        }
        if (!Web.deletes(c)) return;
        long until = SystemClock.uptimeMillis() + patience;
        for (String slot : removed(c)) if (!emptied.contains(slot)) empty(slot, until);
    }

    private static void empty(String slot, long until) {
        for (;;) {
            try {
                Web.forward("session.delete", new JSONObject().put("slot", slot).put("timeoutMs", CALL_MS));
                emptied.add(slot);
                return;
            } catch (Server.Failure f) {
                if (!f.code.equals("in_use") || SystemClock.uptimeMillis() >= until) {
                    Log.i(App.TAG, "a removed browser session waits: " + f.getMessage());
                    return;
                }
            } catch (Exception e) {
                Log.w(App.TAG, "a removed browser session: " + e.getMessage());
                return;
            }
            SystemClock.sleep(200);
        }
    }

    static void delete(Context c) {
        Set<String> gone = new HashSet<>();
        for (String slot : removed(c)) {
            try {
                erase(PROFILES + "/" + SessionNames.FOLDER + slot);
                erase(CACHES + "/" + SessionNames.FOLDER + slot);
                gone.add(slot);
            } catch (Server.Failure | JSONException e) {
                Log.w(App.TAG, "removing a browser session: " + e.getMessage());
            }
        }
        if (gone.isEmpty()) return;
        try {
            forget(gone);
        } catch (Exception e) {
            Log.w(App.TAG, "profiles of the browser: " + e.getMessage());
            return;
        }
        synchronized (Sessions.class) {
            for (String slot : gone) names(c).gone(slot);
            emptied.removeAll(gone);
            save(c);
        }
    }

    private static void erase(String path) throws Server.Failure, JSONException {
        try {
            DataHelper.call(request("delete").put("path", path).put("recursive", true), DELETE_MS);
        } catch (Server.Failure f) {
            if (!f.code.equals("not_found")) throw f;
        }
    }

    private static void forget(Set<String> slots) throws Exception {
        JSONObject state;
        try (DataHelper h = DataHelper.open(request("read").put("path", LOCAL_STATE), CALL_MS)) {
            state = new JSONObject(new String(bytes(h.in, h.reply.getLong("size")), StandardCharsets.UTF_8));
        } catch (Server.Failure f) {
            if (f.code.equals("not_found")) return;
            throw f;
        }
        JSONObject profile = state.optJSONObject("profile");
        if (profile == null) return;
        Set<String> folders = new HashSet<>();
        for (String slot : slots) folders.add(SessionNames.FOLDER + slot);
        JSONObject cache = profile.optJSONObject("info_cache");
        if (cache != null) for (String f : folders) cache.remove(f);
        for (String key : new String[] {"last_active_profiles", "profiles_order"}) {
            JSONArray l = profile.optJSONArray(key);
            if (l == null) continue;
            JSONArray left = new JSONArray();
            for (int i = 0; i < l.length(); i++) if (!folders.contains(l.optString(i))) left.put(l.get(i));
            profile.put(key, left);
        }
        if (folders.contains(profile.optString("last_used"))) profile.remove("last_used");
        byte[] b = state.toString().getBytes(StandardCharsets.UTF_8);
        String written = LOCAL_STATE + ".popcan";
        try (DataHelper h = DataHelper.open(request("write").put("path", written).put("size", b.length), CALL_MS)) {
            h.out.write(b);
            h.out.flush();
            h.next();
        }
        DataHelper.call(request("move").put("from", written).put("to", LOCAL_STATE).put("overwrite", true), CALL_MS);
    }

    private static byte[] bytes(InputStream in, long size) throws IOException {
        if (size > MAX_STATE) throw new IOException("too large");
        ByteArrayOutputStream out = new ByteArrayOutputStream((int) size);
        byte[] buf = new byte[1 << 16];
        for (long left = size; left > 0; ) {
            int n = in.read(buf, 0, (int) Math.min(buf.length, left));
            if (n < 0) throw new IOException("cut short");
            out.write(buf, 0, n);
            left -= n;
        }
        return out.toByteArray();
    }
}
