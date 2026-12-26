package app.popcan.device;

import android.content.BroadcastReceiver;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.SharedPreferences;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageManager;
import android.net.ConnectivityManager;
import android.net.EthernetNetworkSpecifier;
import android.net.InetAddresses;
import android.net.LocalSocket;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Process;
import android.os.SystemClock;
import android.provider.Settings;
import android.system.OsConstants;
import android.util.Log;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Set;
import java.util.TreeMap;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.regex.Pattern;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

final class Network {
    private static final String SOCKET = "popcan.net";
    private static final String PREFS = "net";
    private static final String DIRECT = NetChoice.DIRECT;
    private static final String PRIVATE_DNS_MODE = "private_dns_mode";
    private static final int FIRST_APP_UID = 10000;
    private static final int LAST_APP_UID = 19999;
    private static final int PER_USER_RANGE = 100000;
    private static final int MAX_USER = Apps.MAX_USER;
    private static final int SDK_SANDBOX_OFFSET = 10000;
    private static final int MAX_ROUTES = 16;
    private static final int MAX_MITM_PORTS = 16;
    private static final int MAX_PROXY = 256;
    private static final int MAX_APPS = 4096;
    // System apps that fetch addresses other apps give them. The downloads provider does so with sockets of those apps, so none of its own leaves.
    private static final String DOWNLOADS = "com.android.providers.downloads";
    private static final Set<String> SENDERS = Set.of(DOWNLOADS, "com.android.systemui");
    private static final Pattern ROUTE_ID = Pattern.compile("[a-z0-9-]{1,32}");

    private static final class Uid {
        final int user;
        final List<String> packages;
        final String shared;

        Uid(int user, List<String> packages, String shared) {
            this.user = user;
            this.packages = packages;
            this.shared = shared;
        }

        String key() {
            String base = shared != null ? "shared:" + shared : packages.get(0);
            return user == 0 ? base : user + ":" + base;
        }

        boolean ownsKey(String key) {
            if (key().equals(key)) return true;
            if (user == 0) return packages.contains(key);
            String prefix = user + ":";
            return key.startsWith(prefix) && packages.contains(key.substring(prefix.length()));
        }
    }

    private static App app;
    private static Handler work;
    private static JSONArray routes = new JSONArray();
    private static JSONObject mitm;
    private static String defRoute = DIRECT;
    private static boolean defMitm;
    private static int dnsPort;
    private static boolean dnsAll;
    private static final Map<String, JSONObject> apps = new TreeMap<>();
    private static boolean dnsForced;
    private static String dnsSaved;
    private static Map<Integer, Uid> uids = new TreeMap<>();
    private static final Map<String, Set<String>> joining = new TreeMap<>();
    private static JSONObject helper = new JSONObject();
    private static Set<Integer> steered = new HashSet<>();
    private static final Map<Integer, Long> windows = new TreeMap<>();
    private static final long MAX_WINDOW_MS = 30 * 60 * 1000;
    private static final Runnable expire = Network::expire;

    private static final Object io = new Object();
    private static OutputStream out;
    private static volatile boolean connected;
    private static final AtomicInteger ids = new AtomicInteger();
    private static final Map<Integer, CompletableFuture<JSONObject>> pending = new ConcurrentHashMap<>();
    private static ConnectivityManager.NetworkCallback cellHold;

    private Network() {}

    static void start(App a) {
        app = a;
        HandlerThread t = new HandlerThread("popcan-net");
        t.start();
        work = new Handler(t.getLooper());
        synchronized (Network.class) {
            load();
            forgetRemoved();
            uids = snapshot();
            schedule();
        }
        IntentFilter f = new IntentFilter();
        f.addAction(Intent.ACTION_PACKAGE_ADDED);
        f.addAction(Intent.ACTION_PACKAGE_REMOVED);
        f.addAction(Intent.ACTION_PACKAGE_REPLACED);
        f.addAction(Intent.ACTION_PACKAGE_FULLY_REMOVED);
        f.addDataScheme("package");
        Runnable refresh = Network::packagesChanged;
        a.registerReceiver(new BroadcastReceiver() {
            @Override
            public void onReceive(Context c, Intent i) {
                work.removeCallbacks(refresh);
                work.post(refresh);
            }
        }, f, null, work, Context.RECEIVER_NOT_EXPORTED);
        a.registerReceiver(new BroadcastReceiver() {
            @Override
            public void onReceive(Context c, Intent i) {
                Profiles.removed(c, i.getIntExtra("android.intent.extra.user_handle", 0));
            }
        }, new IntentFilter("android.intent.action.USER_REMOVED"), null, work, Context.RECEIVER_NOT_EXPORTED);
        Thread h = new Thread(Network::loop, "popcan-net-helper");
        h.setDaemon(true);
        h.start();
        ConnectivityManager cm = a.getSystemService(ConnectivityManager.class);
        if (cm != null) {
            try {
                cellHold = new ConnectivityManager.NetworkCallback() {};
                cm.requestNetwork(new NetworkRequest.Builder()
                        .addTransportType(NetworkCapabilities.TRANSPORT_CELLULAR)
                        .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                        .setNetworkSpecifier(new EthernetNetworkSpecifier("cell0"))
                        .build(), cellHold, work);
            } catch (RuntimeException e) {
                Log.w(App.TAG, "cell hold: " + e);
            }
        }
    }

    private static SharedPreferences prefs() {
        return app.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
    }

    private static void load() {
        try {
            JSONObject c = new JSONObject(prefs().getString("config", "{}"));
            routes = c.optJSONArray("routes") != null ? c.getJSONArray("routes") : new JSONArray();
            mitm = c.optJSONObject("mitm");
            JSONObject d = c.optJSONObject("default");
            defRoute = d != null ? d.optString("route", DIRECT) : DIRECT;
            defMitm = d != null && d.optBoolean("mitm", false);
            JSONObject dn = c.optJSONObject("dns");
            dnsPort = dn != null ? dn.optInt("port", 0) : 0;
            dnsAll = dn != null && dn.optBoolean("all", false);
            apps.clear();
            JSONObject a = c.optJSONObject("apps");
            if (a != null) {
                for (java.util.Iterator<String> it = a.keys(); it.hasNext(); ) {
                    String k = it.next();
                    apps.put(k, a.getJSONObject(k));
                }
            }
            dnsForced = c.optBoolean("dnsForced", false);
            dnsSaved = c.isNull("dnsSaved") ? null : c.optString("dnsSaved", null);
        } catch (JSONException e) {
            Log.w(App.TAG, "net config: " + e);
        }
    }

    private static void save() throws JSONException {
        JSONObject a = new JSONObject();
        for (Map.Entry<String, JSONObject> e : apps.entrySet()) a.put(e.getKey(), e.getValue());
        JSONObject c = new JSONObject().put("routes", routes).put("mitm", mitm == null ? JSONObject.NULL : mitm)
                .put("default", new JSONObject().put("route", defRoute).put("mitm", defMitm)).put("apps", a)
                .put("dnsForced", dnsForced).put("dnsSaved", dnsSaved == null ? JSONObject.NULL : dnsSaved).put("dns", dnsJson());
        prefs().edit().putString("config", c.toString()).commit();
    }

    static boolean isAppUid(int uid) {
        int user = uid / PER_USER_RANGE;
        int appId = uid % PER_USER_RANGE;
        return uid >= FIRST_APP_UID && user >= 0 && user <= MAX_USER && appId >= FIRST_APP_UID && appId <= LAST_APP_UID;
    }

    @SuppressWarnings("unchecked")
    private static Map<Integer, Uid> snapshot() {
        PackageManager pm = app.getPackageManager();
        Map<Integer, List<String>> pkgs = new TreeMap<>();
        for (int user : Profiles.userIds(app)) {
            List<ApplicationInfo> list;
            if (user == 0) {
                list = pm.getInstalledApplications(0);
            } else {
                try {
                    list = (List<ApplicationInfo>) PackageManager.class
                            .getMethod("getInstalledApplicationsAsUser", int.class, int.class)
                            .invoke(pm, 0, user);
                } catch (ReflectiveOperationException e) {
                    continue;
                }
            }
            if (list == null) continue;
            for (ApplicationInfo ai : list) {
                if (!isAppUid(ai.uid)) continue;
                pkgs.computeIfAbsent(ai.uid, k -> new ArrayList<>()).add(ai.packageName);
            }
        }
        Map<Integer, Uid> m = new TreeMap<>();
        for (Map.Entry<Integer, List<String>> e : pkgs.entrySet()) {
            List<String> l = e.getValue();
            l.sort(null);
            String name = pm.getNameForUid(e.getKey());
            String shared = name != null && name.indexOf(':') > 0 ? name.substring(0, name.indexOf(':')) : null;
            m.put(e.getKey(), new Uid(e.getKey() / PER_USER_RANGE, l, shared));
        }
        return m;
    }

    private static JSONObject uidJson(int uid, Uid u) throws JSONException {
        JSONObject o = new JSONObject().put("uid", uid).put("packages", new JSONArray(u.packages));
        if (u.shared != null) o.put("sharedUserId", u.shared);
        return o;
    }

    static void packagesChanged() {
        try {
            JSONArray added = new JSONArray();
            JSONArray removed = new JSONArray();
            synchronized (Network.class) {
                Map<Integer, Uid> now = snapshot();
                for (Map.Entry<Integer, Uid> e : now.entrySet()) {
                    Uid old = uids.get(e.getKey());
                    if (old == null || !old.packages.equals(e.getValue().packages) || !Objects.equals(old.shared, e.getValue().shared)) {
                        added.put(uidJson(e.getKey(), e.getValue()));
                    }
                }
                for (Integer uid : uids.keySet()) if (!now.containsKey(uid)) removed.put(uid);
                uids = now;
                if (added.length() == 0 && removed.length() == 0) return;
                try {
                    push();
                } catch (Server.Failure f) {
                    Log.d(App.TAG, "net: " + f.getMessage());
                }
            }
            Server.emit("net.uids", new JSONObject().put("added", added).put("removed", removed));
        } catch (JSONException e) {
            Log.w(App.TAG, "net packages: " + e);
        }
    }

    private static String[] choice(int uid) {
        int base = baseUid(uid);
        JSONObject e = entry(uid);
        String route = defRoute;
        boolean m = defMitm;
        if (e != null && e.has("route")) route = e.optString("route", DIRECT);
        if (e != null && e.has("mitm") && !expired(e)) m = e.optBoolean("mitm", false);
        if (!isAppUid(base) || base % PER_USER_RANGE == Process.myUid()) return new String[] {DIRECT, "false"};
        return new String[] {route, String.valueOf(m)};
    }

    private static boolean dnsOn(int uid, String route) {
        int base = baseUid(uid);
        if (dnsPort == 0 || !route.equals(DIRECT) || !isAppUid(base) || base % PER_USER_RANGE == Process.myUid()) return false;
        JSONObject e = entry(uid);
        return e == null || !e.has("dns") || e.optBoolean("dns", true);
    }

    private static Object dnsJson() throws JSONException {
        return dnsPort == 0 ? JSONObject.NULL : new JSONObject().put("port", dnsPort).put("all", dnsAll);
    }

    private static boolean expired(JSONObject e) {
        return e.has("mitmUntil") && e.optLong("mitmUntil") <= System.currentTimeMillis();
    }

    private static int baseUid(int uid) {
        int appId = uid % PER_USER_RANGE;
        return appId > LAST_APP_UID ? uid - SDK_SANDBOX_OFFSET : uid;
    }

    private static JSONObject entry(int uid) {
        Uid u = uids.get(baseUid(uid));
        return u == null ? null : effective(u);
    }

    private static NetChoice stored(String key) {
        JSONObject e = apps.get(key);
        if (e == null) return null;
        boolean m = e.has("mitm") && !expired(e);
        return new NetChoice(e.has("route") ? e.optString("route") : null, m ? (Boolean) e.optBoolean("mitm") : null, m ? e.optLong("mitmUntil") : 0,
                e.has("dns") ? (Boolean) e.optBoolean("dns") : null, e.has("decrypt") ? e.optString("decrypt") : null);
    }

    private static JSONObject effective(Uid u) {
        JSONObject own = apps.get(u.key());
        if (u.shared == null) return own;
        Set<String> members = new java.util.TreeSet<>(u.packages);
        members.addAll(joining.getOrDefault(u.shared, Set.of()));
        if (members.stream().noneMatch(apps::containsKey)) return own;
        List<NetChoice> choices = new ArrayList<>();
        for (String p : members) choices.add(stored(u.user == 0 ? p : u.user + ":" + p));
        NetChoice c = NetChoice.strictest(stored(u.key()), choices, new NetChoice(defRoute, defMitm, 0, true, "always"));
        try {
            JSONObject e = new JSONObject().put("route", c.route).put("mitm", c.mitm).put("dns", c.dns).put("decrypt", c.decrypt);
            if (c.mitmUntil > 0) e.put("mitmUntil", c.mitmUntil);
            return e;
        } catch (JSONException x) {
            throw new IllegalStateException(x);
        }
    }

    static void joining(String pkg, String shared, boolean on) {
        if (shared == null) return;
        synchronized (Network.class) {
            Set<String> s = joining.computeIfAbsent(shared, k -> new java.util.TreeSet<>());
            boolean changed = on ? s.add(pkg) : s.remove(pkg);
            if (s.isEmpty()) joining.remove(shared);
            if (!changed || !apps.containsKey(pkg) || !on && installed(pkg) != null) return;
            if (uids.values().stream().noneMatch(u -> shared.equals(u.shared))) return;
            try {
                push();
            } catch (Server.Failure f) {
                Log.d(App.TAG, "net: " + f.getMessage());
            }
        }
    }

    private static Uid installed(String key) {
        for (Uid u : uids.values()) if (u.ownsKey(key)) return u;
        return null;
    }

    private static boolean pendingStricter() {
        Set<Integer> users = null;
        for (String key : apps.keySet()) {
            if (installed(key) != null) continue;
            if (users == null) users = users();
            if (NetChoice.orphaned(key, users)) continue;
            NetChoice c = stored(key);
            if (c.route != null && !c.route.equals(DIRECT) && !c.route.equals(defRoute)) return true;
            if (c.mitm != null && c.mitm && !defMitm) return true;
        }
        return false;
    }

    private static Set<Integer> users() {
        try {
            return new HashSet<>(Profiles.withRemoved(app));
        } catch (Exception e) {
            Log.w(App.TAG, "net users: " + e);
            return null;
        }
    }

    private static boolean forgetRemoved() {
        Set<Integer> users = users();
        if (!apps.keySet().removeIf(k -> NetChoice.orphaned(k, users))) return false;
        try {
            save();
        } catch (JSONException e) {
            Log.w(App.TAG, "net config: " + e);
        }
        return true;
    }

    static synchronized void profileGone() {
        if (app == null || !forgetRemoved()) return;
        uids = snapshot();
        try {
            push();
        } catch (Server.Failure f) {
            Log.d(App.TAG, "net: " + f.getMessage());
        }
    }

    private static long windowUntil(int uid) {
        Long t = windows.get(baseUid(uid));
        return t != null && t > System.currentTimeMillis() ? t : 0;
    }

    private static String policy(int uid) {
        JSONObject e = entry(uid);
        return e != null ? e.optString("decrypt", "always") : "always";
    }

    private static boolean decrypting(int uid) {
        if (!Boolean.parseBoolean(choice(uid)[1])) return false;
        return policy(uid).equals("always") || windowUntil(uid) > 0;
    }

    private static void decision(JSONObject o, int uid) throws JSONException {
        JSONObject e = entry(uid);
        o.put("decrypt", policy(uid)).put("decrypting", decrypting(uid));
        if (e != null && e.has("mitmUntil") && !expired(e)) o.put("mitmUntil", e.optLong("mitmUntil"));
        long w = windowUntil(uid);
        if (w > 0) o.put("windowUntil", w);
    }

    private static void schedule() {
        long now = System.currentTimeMillis(), next = Long.MAX_VALUE;
        for (JSONObject e : apps.values()) if (e.has("mitmUntil")) next = Math.min(next, e.optLong("mitmUntil"));
        for (long t : windows.values()) next = Math.min(next, t);
        work.removeCallbacks(expire);
        if (next != Long.MAX_VALUE) work.postDelayed(expire, Math.max(0, next - now) + 50);
    }

    private static void expire() {
        synchronized (Network.class) {
            long now = System.currentTimeMillis();
            boolean steering = false, windowed = false;
            for (java.util.Iterator<Map.Entry<String, JSONObject>> it = apps.entrySet().iterator(); it.hasNext(); ) {
                JSONObject e = it.next().getValue();
                if (e.has("mitmUntil") && e.optLong("mitmUntil") <= now) {
                    e.remove("mitmUntil");
                    e.remove("mitm");
                    e.remove("decrypt");
                    if (e.length() == 0) it.remove();
                    steering = true;
                }
            }
            windowed = windows.values().removeIf(t -> t <= now);
            try {
                if (steering) {
                    save();
                    push();
                } else if (windowed) {
                    Server.emit("net.changed", stateLocked());
                }
            } catch (Server.Failure | JSONException f) {
                Log.w(App.TAG, "net expire: " + f.getMessage());
            }
            schedule();
        }
    }

    static synchronized JSONObject window(JSONObject p) throws Exception {
        Object d = p.opt("durationMs");
        if (!(d instanceof Number) || ((Number) d).longValue() < 0 || ((Number) d).longValue() > MAX_WINDOW_MS) {
            throw new Server.Failure("bad_params", "durationMs must be 0 to " + MAX_WINDOW_MS);
        }
        long ms = ((Number) d).longValue();
        int user = Apps.user(p);
        Set<Integer> targets = new java.util.TreeSet<>();
        JSONArray pk = Limits.list(p, "packages");
        for (int i = 0; i < pk.length(); i++) {
            String pkg = pk.optString(i, "");
            try {
                targets.add(Apps.packageUid(app, pkg, user));
            } catch (PackageManager.NameNotFoundException e) {
                throw new Server.Failure("not_found", "no package " + pkg);
            }
        }
        JSONArray us = Limits.list(p, "uids");
        for (int i = 0; i < us.length(); i++) targets.add(us.optInt(i, -1));
        if (targets.isEmpty()) throw new Server.Failure("bad_params", "name packages or uids");
        for (int uid : targets) {
            if (!isAppUid(uid)) throw new Server.Failure("bad_params", "uid " + uid + " is not an app uid");
        }
        long until = System.currentTimeMillis() + ms;
        for (int uid : targets) {
            if (ms == 0) windows.remove(uid);
            else windows.put(uid, until);
        }
        schedule();
        JSONObject st = stateLocked();
        Server.emit("net.changed", st);
        return st;
    }

    private static JSONObject compiled() throws JSONException {
        JSONObject u = new JSONObject();
        JSONObject def = new JSONObject();
        if (pendingStricter()) def.put("reject", true);
        else def.put("route", defRoute).put("mitm", defMitm).put("dns", dnsPort != 0 && defRoute.equals(DIRECT));
        boolean all = def.has("reject") || !defRoute.equals(DIRECT) || defMitm || dnsPort != 0;
        for (Integer uid : uids.keySet()) {
            String[] c = choice(uid);
            boolean m = Boolean.parseBoolean(c[1]);
            boolean d = dnsOn(uid, c[0]);
            if (!all && c[0].equals(DIRECT) && !m && !d) continue;
            JSONObject ch = new JSONObject().put("route", c[0]).put("mitm", m);
            if (d) ch.put("dns", true);
            u.put(String.valueOf(uid), ch);
            u.put(String.valueOf(uid + SDK_SANDBOX_OFFSET), ch);
        }
        JSONObject s = new JSONObject().put("routes", routes).put("uids", u);
        JSONArray senders = new JSONArray();
        for (Map.Entry<Integer, Uid> e : uids.entrySet()) if (sender(e.getValue()) != null) senders.put(e.getKey());
        if (senders.length() > 0) s.put("senders", senders);
        if (all) s.put("default", def);
        if (mitm != null) s.put("mitm", mitm);
        if (dnsPort != 0) s.put("dns", new JSONObject().put("port", dnsPort).put("resolver", dnsAll));
        return s;
    }

    static JSONObject request(String method, JSONObject params) throws Server.Failure {
        int id = ids.incrementAndGet();
        CompletableFuture<JSONObject> f = new CompletableFuture<>();
        pending.put(id, f);
        try {
            synchronized (io) {
                if (out == null) throw new Server.Failure("helper_unavailable", "popcan-net is not connected");
                JSONObject req = new JSONObject().put("id", id).put("method", method).put("params", params);
                out.write((req.toString() + "\n").getBytes(StandardCharsets.UTF_8));
                out.flush();
            }
            JSONObject rep = f.get(5, TimeUnit.SECONDS);
            if (!rep.optBoolean("ok", false)) {
                JSONObject err = rep.optJSONObject("error");
                throw new Server.Failure(err != null && "bad_params".equals(err.optString("code")) ? "bad_params" : "internal",
                        err != null ? err.optString("message") : "popcan-net failed");
            }
            return rep.optJSONObject("result") != null ? rep.optJSONObject("result") : new JSONObject();
        } catch (IOException | ExecutionException e) {
            throw new Server.Failure("helper_unavailable", e.toString());
        } catch (TimeoutException e) {
            throw new Server.Failure("timeout", "popcan-net did not answer");
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new Server.Failure("internal", "interrupted");
        } catch (JSONException e) {
            throw new Server.Failure("internal", e.toString());
        } finally {
            pending.remove(id);
        }
    }

    private static void push() throws Server.Failure {
        JSONObject s;
        try {
            s = compiled();
        } catch (JSONException e) {
            throw new Server.Failure("internal", e.toString());
        }
        boolean steering = s.has("default") || s.optJSONObject("uids").length() > 0;
        privateDns(steering);
        try {
            helper = request("apply", s);
        } catch (Server.Failure f) {
            if (f.code.equals("timeout")) work.post(Network::helperChanged);
            throw f;
        }
        Set<Integer> freed = steered;
        steered = new HashSet<>();
        for (int uid : uids.keySet()) if (!choice(uid)[0].equals(DIRECT)) steered.add(uid);
        freed.removeAll(steered);
        freed.retainAll(uids.keySet());
        if (!freed.isEmpty()) retrySoon(freed);
        List<Integer> nets = new ArrayList<>();
        ConnectivityManager cm = app.getSystemService(ConnectivityManager.class);
        for (android.net.Network n : cm.getAllNetworks()) {
            try {
                nets.add(Integer.parseInt(n.toString()));
            } catch (NumberFormatException ignored) {
            }
        }
        try {
            request("flushDns", new JSONObject().put("netIds", new JSONArray(nets)));
        } catch (Server.Failure | JSONException e) {
            Log.d(App.TAG, "net flush: " + e);
        }
        try {
            Server.emit("net.changed", stateLocked());
        } catch (JSONException e) {
            Log.w(App.TAG, "net state: " + e);
        }
    }

    private static void retrySoon(Set<Integer> of) {
        new Thread(() -> {
            try {
                retry(of);
            } catch (Exception e) {
                Log.w(App.TAG, "downloads: " + e);
            }
        }, "popcan-downloads").start();
    }

    private static JSONObject retry(Set<Integer> of) throws Exception {
        return Web.forward("downloads.retry", new JSONObject().put("uids", new JSONArray(of)).put("timeoutMs", 30000));
    }

    static JSONObject retryDownloads(JSONObject p) throws Exception {
        JSONArray l = Limits.list(p, "uids");
        Set<Integer> of = new HashSet<>();
        for (int i = 0; i < l.length(); i++) {
            int uid = l.optInt(i, -1);
            if (!isAppUid(uid)) throw new Server.Failure("bad_params", "uid " + uid + " is not an app uid");
            of.add(uid);
        }
        if (of.isEmpty()) throw new Server.Failure("bad_params", "name uids");
        return retry(of);
    }

    private static void helperChanged() {
        synchronized (Network.class) {
            try {
                helper = request("state", new JSONObject());
                Server.emit("net.changed", stateLocked());
            } catch (Server.Failure | JSONException e) {
                Log.d(App.TAG, "net state: " + e.getMessage());
            }
        }
    }

    private static void privateDns(boolean steering) {
        ContentResolver cr = app.getContentResolver();
        try {
            if (steering) {
                if (!dnsForced) {
                    dnsSaved = Settings.Global.getString(cr, PRIVATE_DNS_MODE);
                    dnsForced = true;
                    save();
                }
                if (!"off".equals(Settings.Global.getString(cr, PRIVATE_DNS_MODE))) Settings.Global.putString(cr, PRIVATE_DNS_MODE, "off");
            } else if (dnsForced) {
                Settings.Global.putString(cr, PRIVATE_DNS_MODE, dnsSaved);
                dnsForced = false;
                dnsSaved = null;
                save();
            }
        } catch (SecurityException | JSONException e) {
            Log.w(App.TAG, "private dns: " + e);
        }
    }

    private static void loop() {
        for (;;) {
            try (LocalSocket s = new LocalSocket()) {
                Sockets.connect(s, SOCKET, 0);
                synchronized (io) {
                    out = s.getOutputStream();
                }
                connected = true;
                Server.emit("net.helper", new JSONObject().put("connected", true));
                work.post(() -> {
                    synchronized (Network.class) {
                        try {
                            push();
                        } catch (Server.Failure f) {
                            Log.w(App.TAG, "net push: " + f.getMessage());
                        }
                    }
                });
                BufferedReader in = new BufferedReader(new InputStreamReader(s.getInputStream(), StandardCharsets.UTF_8));
                String line;
                while ((line = in.readLine()) != null) {
                    try {
                        JSONObject rep = new JSONObject(line);
                        if (rep.optString("event").equals("state")) work.post(Network::helperChanged);
                        CompletableFuture<JSONObject> f = pending.get(rep.optInt("id", -1));
                        if (f != null) f.complete(rep);
                    } catch (JSONException e) {
                        Log.w(App.TAG, "popcan-net reply: " + e);
                    }
                }
            } catch (IOException | JSONException e) {
                Log.d(App.TAG, "popcan-net: " + e);
            } finally {
                synchronized (io) {
                    out = null;
                }
                for (CompletableFuture<JSONObject> f : pending.values()) f.completeExceptionally(new IOException("popcan-net disconnected"));
                if (connected) {
                    connected = false;
                    try {
                        Server.emit("net.helper", new JSONObject().put("connected", false));
                    } catch (JSONException ignored) {
                    }
                }
            }
            SystemClock.sleep(1000);
        }
    }

    private static JSONObject available() throws JSONException {
        JSONObject a = helper.optJSONObject("available");
        return a != null ? a : new JSONObject().put("redirect", false).put("tproxy", false).put("ipv6", false).put("dns", false);
    }

    private static JSONArray held() throws JSONException {
        JSONArray l = new JSONArray(), of = helper.optJSONArray("held");
        for (int i = 0; of != null && i < of.length(); i++) {
            int uid = of.getInt(i);
            Uid u = uids.get(uid);
            String p = u == null ? null : sender(u);
            if (p != null && !p.equals(DOWNLOADS)) l.put(new JSONObject().put("package", p).put("uid", uid).put("user", u.user));
        }
        return l;
    }

    private static String sender(Uid u) {
        for (String p : u.packages) if (SENDERS.contains(p)) return p;
        return null;
    }

    private static boolean hasRoute(String id) {
        for (int i = 0; i < routes.length(); i++) if (routes.optJSONObject(i).optString("id").equals(id)) return true;
        return false;
    }

    private static JSONObject stateLocked() throws JSONException {
        JSONObject h = new JSONObject().put("connected", connected).put("applied", helper.optBoolean("applied", false));
        if (helper.has("error")) h.put("error", helper.optString("error"));
        JSONArray degraded = new JSONArray();
        boolean tproxy = available().optBoolean("tproxy", false);
        for (int i = 0; i < routes.length(); i++) {
            JSONObject r = routes.getJSONObject(i);
            if (r.has("udp") && !tproxy) degraded.put(r.getString("id"));
        }
        JSONArray list = new JSONArray();
        for (Map.Entry<String, JSONObject> e : apps.entrySet()) {
            JSONObject o = new JSONObject();
            String key = e.getKey();
            int keyUser = NetChoice.userOf(key);
            String bare = keyUser == 0 ? key : key.substring(key.indexOf(':') + 1);
            if (keyUser != 0) o.put("user", keyUser);
            if (bare.startsWith("shared:")) o.put("sharedUserId", bare.substring(7));
            else o.put("package", bare);
            for (Map.Entry<Integer, Uid> u : uids.entrySet()) {
                if (u.getValue().ownsKey(key)) {
                    o.put("uid", u.getKey()).put("packages", new JSONArray(u.getValue().packages));
                    if (u.getValue().shared != null) o.put("sharedUserId", u.getValue().shared);
                    String[] c = choice(u.getKey());
                    o.put("route", c[0]).put("mitm", Boolean.parseBoolean(c[1])).put("dns", dnsOn(u.getKey(), c[0]));
                    decision(o, u.getKey());
                }
            }
            if (!o.has("uid")) {
                String r = e.getValue().optString("route", defRoute);
                boolean d = dnsPort != 0 && r.equals(DIRECT) && e.getValue().optBoolean("dns", true);
                o.put("route", r).put("mitm", e.getValue().optBoolean("mitm", defMitm)).put("dns", d);
            }
            list.put(o);
        }
        String dns = Settings.Global.getString(app.getContentResolver(), PRIVATE_DNS_MODE);
        return new JSONObject().put("available", available()).put("helper", h).put("routes", routes)
                .put("mitm", mitm == null ? JSONObject.NULL : mitm)
                .put("default", new JSONObject().put("route", defRoute).put("mitm", defMitm)).put("dns", dnsJson())
                .put("newApps", pendingStricter() ? "reject" : "default").put("held", held())
                .put("apps", list).put("windows", windowList()).put("degraded", degraded).put("privateDns", dns == null ? JSONObject.NULL : dns);
    }

    private static JSONArray windowList() throws JSONException {
        JSONArray a = new JSONArray();
        long now = System.currentTimeMillis();
        for (Map.Entry<Integer, Long> w : windows.entrySet()) {
            if (w.getValue() <= now) continue;
            Uid u = uids.get(w.getKey());
            JSONObject o = new JSONObject().put("uid", w.getKey()).put("until", w.getValue());
            if (u != null) o.put("packages", new JSONArray(u.packages));
            a.put(o);
        }
        return a;
    }

    static synchronized JSONObject state() throws JSONException {
        return stateLocked();
    }

    private static int port(JSONObject o, String key, boolean optional) throws Server.Failure {
        if (optional && !o.has(key)) return 0;
        Object v = o.opt(key);
        if (!(v instanceof Integer) || (Integer) v < 1 || (Integer) v > 65535) throw new Server.Failure("bad_params", key + " must be a port, 1 to 65535");
        return (Integer) v;
    }

    private static JSONObject route(JSONObject r) throws Exception {
        String id = r.optString("id", "");
        if (!ROUTE_ID.matcher(id).matches() || id.equals(DIRECT)) throw new Server.Failure("bad_params", "route id must match [a-z0-9-]{1,32} and not be direct");
        JSONObject o = new JSONObject().put("id", id).put("tcp", port(r, "tcp", false));
        if (r.has("udp")) o.put("udp", port(r, "udp", true));
        if (r.has("dns")) o.put("dns", port(r, "dns", true));
        if (r.has("proxy")) {
            String p = Limits.text(r, "proxy");
            if (p.length() > MAX_PROXY || p.chars().anyMatch(c -> c < 0x20 || c == 0x7f)) throw new Server.Failure("bad_params", "proxy is too long or holds control characters");
            o.put("proxy", p);
        }
        return o;
    }

    private static JSONObject mitmOf(JSONObject m) throws Exception {
        JSONObject o = new JSONObject().put("tcp", port(m, "tcp", false));
        if (m.has("ports")) {
            JSONArray in = m.optJSONArray("ports");
            if (in == null || in.length() == 0 || in.length() > MAX_MITM_PORTS) throw new Server.Failure("bad_params", "mitm.ports: 1 to " + MAX_MITM_PORTS + " ports");
            JSONArray ports = new JSONArray();
            for (int i = 0; i < in.length(); i++) ports.put(port(new JSONObject().put("p", in.opt(i)), "p", false));
            o.put("ports", ports);
        }
        String quic = m.optString("quic", "reject");
        if (!quic.equals("reject")) throw new Server.Failure("bad_params", "mitm.quic must be reject");
        return o.put("quic", quic);
    }

    private static void checkSteerable(boolean steering) throws Server.Failure {
        if (steering && connected && helper.has("available") && !helper.optJSONObject("available").optBoolean("redirect", false)) {
            throw new Server.Failure("unsupported", "the kernel takes no REDIRECT rules");
        }
    }

    private static boolean wouldSteer(String route, boolean m, Map<String, JSONObject> a) {
        if (!route.equals(DIRECT) || m || dnsPort != 0) return true;
        for (JSONObject e : a.values()) {
            if (!e.optString("route", DIRECT).equals(DIRECT) || e.optBoolean("mitm", false)) return true;
        }
        return false;
    }

    private static JSONObject commit() throws Exception {
        save();
        schedule();
        push();
        return stateLocked();
    }

    static synchronized JSONObject setRoutes(JSONObject p) throws Exception {
        JSONArray in = p.optJSONArray("routes");
        if (in == null || in.length() > MAX_ROUTES) throw new Server.Failure("bad_params", "routes must be an array of at most " + MAX_ROUTES);
        JSONArray next = new JSONArray();
        Set<String> seen = new HashSet<>();
        for (int i = 0; i < in.length(); i++) {
            JSONObject r = in.optJSONObject(i);
            if (r == null) throw new Server.Failure("bad_params", "routes must hold objects");
            JSONObject o = route(r);
            if (!seen.add(o.getString("id"))) throw new Server.Failure("bad_params", "route " + o.getString("id") + " is listed twice");
            next.put(o);
        }
        JSONObject nextMitm = mitm;
        if (p.has("mitm")) nextMitm = p.isNull("mitm") ? null : mitmOf(p.getJSONObject("mitm"));
        List<String> used = new ArrayList<>(Arrays.asList(defRoute));
        boolean mitmUsed = defMitm;
        for (JSONObject e : apps.values()) {
            if (e.has("route")) used.add(e.optString("route"));
            mitmUsed |= e.optBoolean("mitm", false);
        }
        for (String id : used) {
            if (!id.equals(DIRECT) && !seen.contains(id)) throw new Server.Failure("bad_params", "route " + id + " is still chosen; change those choices first");
        }
        if (nextMitm == null && mitmUsed) throw new Server.Failure("bad_params", "mitm is still chosen; change those choices first");
        routes = next;
        mitm = nextMitm;
        return commit();
    }

    private static String routeParam(Object v) throws Server.Failure {
        if (!(v instanceof String)) throw new Server.Failure("bad_params", "route must be direct or a route id");
        String r = (String) v;
        if (!r.equals(DIRECT) && !hasRoute(r)) throw new Server.Failure("bad_params", "no route " + r);
        return r;
    }

    static synchronized JSONObject setDefault(JSONObject p) throws Exception {
        String r = routeParam(p.opt("route"));
        boolean m = p.optBoolean("mitm", false);
        if (m && mitm == null) throw new Server.Failure("bad_params", "no mitm listener; set it with net.routes.set");
        checkSteerable(wouldSteer(r, m, apps));
        defRoute = r;
        defMitm = m;
        return commit();
    }

    static synchronized JSONObject setApps(JSONObject p) throws Exception {
        JSONArray in = Limits.items(p, "apps");
        PackageManager pm = app.getPackageManager();
        packagesChanged();
        Map<String, JSONObject> next = new TreeMap<>();
        for (Map.Entry<String, JSONObject> e : apps.entrySet()) next.put(e.getKey(), new JSONObject(e.getValue().toString()));
        for (int i = 0; i < in.length(); i++) {
            JSONObject a = in.optJSONObject(i);
            if (a == null) throw new Server.Failure("bad_params", "apps must hold objects");
            int user = Apps.user(a);
            int uid;
            String pkg = null;
            if (a.has("package")) {
                pkg = Limits.id(a, "package");
                try {
                    uid = Apps.packageUid(app, pkg, user);
                } catch (PackageManager.NameNotFoundException e) {
                    if (a.has("uid")) throw new Server.Failure("not_found", "no package " + pkg);
                    if (!Packages.PACKAGE.matcher(pkg).matches()) throw new Server.Failure("bad_params", "package must be a package name");
                    uid = 0;
                }
                if (a.has("uid") && a.optInt("uid", -1) != uid) throw new Server.Failure("bad_params", pkg + " has uid " + uid);
            } else if (a.has("uid")) {
                uid = a.optInt("uid", -1);
            } else {
                throw new Server.Failure("bad_params", "each app needs package or uid");
            }
            String key = user == 0 || pkg == null ? pkg : user + ":" + pkg;
            if (uid != 0) {
                if (!isAppUid(uid)) throw new Server.Failure("bad_params", "uid " + uid + " is not an app uid");
                Uid u = uids.get(uid);
                if (u == null) throw new Server.Failure("not_found", "no app with uid " + uid);
                if (u.shared != null && !a.has("uid")) {
                    throw new Server.Failure("bad_params", "shares uid " + uid + " with " + u.packages + "; pass uid to set them together");
                }
                key = u.key();
                String prefix = u.user == 0 ? "" : u.user + ":";
                List<String> scopedPkgs = new ArrayList<>(u.packages.size());
                for (String pName : u.packages) scopedPkgs.add(prefix + pName);
                if (u.shared != null && scopedPkgs.stream().anyMatch(next::containsKey)) {
                    JSONObject merged = effective(u);
                    List<String> from = new ArrayList<>(scopedPkgs);
                    from.add(key);
                    for (String f : new String[] {"route", "mitm", "dns", "decrypt"}) {
                        if (from.stream().noneMatch(k -> next.containsKey(k) && next.get(k).has(f))) merged.remove(f);
                    }
                    next.keySet().removeAll(scopedPkgs);
                    next.put(key, merged);
                }
            }
            JSONObject e = next.containsKey(key) ? next.get(key) : new JSONObject();
            if (a.has("route")) {
                if (a.isNull("route")) e.remove("route");
                else e.put("route", routeParam(a.get("route")));
            }
            if (a.has("mitm")) {
                if (a.isNull("mitm")) e.remove("mitm");
                else if (!(a.get("mitm") instanceof Boolean)) throw new Server.Failure("bad_params", "mitm must be true, false or null");
                else if (a.getBoolean("mitm") && mitm == null) throw new Server.Failure("bad_params", "no mitm listener; set it with net.routes.set");
                else e.put("mitm", a.getBoolean("mitm"));
            }
            if (a.has("mitmUntil")) {
                if (a.isNull("mitmUntil")) e.remove("mitmUntil");
                else if (!(a.get("mitmUntil") instanceof Number) || a.getLong("mitmUntil") <= System.currentTimeMillis()) {
                    throw new Server.Failure("bad_params", "mitmUntil must be a time in the future, in ms since the epoch, or null");
                } else e.put("mitmUntil", a.getLong("mitmUntil"));
            }
            if (a.has("decrypt")) {
                if (a.isNull("decrypt")) e.remove("decrypt");
                else if (!"always".equals(a.opt("decrypt")) && !"window".equals(a.opt("decrypt"))) throw new Server.Failure("bad_params", "decrypt must be always, window or null");
                else e.put("decrypt", a.getString("decrypt"));
            }
            if (a.has("dns")) {
                if (a.isNull("dns")) e.remove("dns");
                else if (!(a.get("dns") instanceof Boolean)) throw new Server.Failure("bad_params", "dns must be true, false or null");
                else e.put("dns", a.getBoolean("dns"));
            }
            if (!e.has("mitm") || !e.optBoolean("mitm")) e.remove("mitmUntil");
            if (e.length() == 0) next.remove(key);
            else next.put(key, e);
        }
        if (next.size() > MAX_APPS) throw new Server.Failure("bad_params", "more than " + MAX_APPS + " choices");
        checkSteerable(wouldSteer(defRoute, defMitm, next));
        apps.clear();
        apps.putAll(next);
        return commit();
    }

    static synchronized JSONObject setDns(JSONObject p) throws Exception {
        if (!p.has("port")) throw new Server.Failure("bad_params", "port must be a port, 1 to 65535, or null");
        if (p.isNull("port")) {
            dnsPort = 0;
            dnsAll = false;
            return commit();
        }
        int port = port(p, "port", false);
        Object all = p.opt("all");
        if (all != null && !(all instanceof Boolean)) throw new Server.Failure("bad_params", "all must be true or false");
        checkSteerable(true);
        if (connected && helper.has("available") && !helper.optJSONObject("available").optBoolean("dns", false)) {
            throw new Server.Failure("unsupported", "the kernel can't match the resolver's queries to apps");
        }
        dnsPort = port;
        dnsAll = all != null && (Boolean) all;
        return commit();
    }

    static synchronized JSONObject clearApps() throws Exception {
        apps.clear();
        return commit();
    }

    static synchronized JSONObject reset() throws Exception {
        apps.clear();
        routes = new JSONArray();
        mitm = null;
        defRoute = DIRECT;
        defMitm = false;
        dnsPort = 0;
        dnsAll = false;
        return commit();
    }

    static synchronized JSONObject uidList() throws JSONException {
        packagesChanged();
        JSONArray a = new JSONArray();
        for (Map.Entry<Integer, Uid> e : uids.entrySet()) a.put(uidJson(e.getKey(), e.getValue()));
        return new JSONObject().put("uids", a);
    }

    private static InetSocketAddress endpoint(JSONObject p, String host, String port) throws Server.Failure {
        String h = p.optString(host, "");
        if (h.length() > 64 || !InetAddresses.isNumericAddress(h)) throw new Server.Failure("bad_params", host + " must be an IP address");
        Object v = p.opt(port);
        if (!(v instanceof Integer) || (Integer) v < 0 || (Integer) v > 65535) throw new Server.Failure("bad_params", port + " must be 0 to 65535");
        return new InetSocketAddress(InetAddresses.parseNumericAddress(h), (Integer) v);
    }

    static JSONObject owner(JSONObject p) throws Exception {
        String proto = p.optString("proto", "");
        int protocol;
        if (proto.equals("tcp")) protocol = OsConstants.IPPROTO_TCP;
        else if (proto.equals("udp")) protocol = OsConstants.IPPROTO_UDP;
        else throw new Server.Failure("bad_params", "proto must be tcp or udp");
        InetSocketAddress src = endpoint(p, "src", "srcPort");
        InetSocketAddress dst = endpoint(p, "dst", "dstPort");
        ConnectivityManager cm = app.getSystemService(ConnectivityManager.class);
        int uid = cm.getConnectionOwnerUid(protocol, src, dst);
        if (uid == Process.INVALID_UID) throw new Server.Failure("not_found", "no socket with that address pair");
        PackageManager pm = app.getPackageManager();
        String[] pkgs = pm.getPackagesForUid(uid);
        List<String> l = pkgs == null ? new ArrayList<>() : new ArrayList<>(Arrays.asList(pkgs));
        l.sort(null);
        JSONObject o = new JSONObject().put("uid", uid).put("packages", new JSONArray(l));
        String name = pm.getNameForUid(uid);
        if (name != null && name.indexOf(':') > 0) o.put("sharedUserId", name.substring(0, name.indexOf(':')));
        String[] c;
        synchronized (Network.class) {
            c = choice(uid);
        }
        o.put("route", c[0]).put("mitm", Boolean.parseBoolean(c[1]));
        synchronized (Network.class) {
            o.put("dns", dnsOn(uid, c[0]));
            decision(o, uid);
        }
        return o;
    }
}
