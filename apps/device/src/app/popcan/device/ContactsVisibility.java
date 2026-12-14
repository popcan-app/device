package app.popcan.device;

import android.accounts.AccountManager;
import android.accounts.AuthenticatorDescription;
import android.content.BroadcastReceiver;
import android.content.ContentProvider;
import android.content.ContentValues;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.database.ContentObserver;
import android.database.Cursor;
import android.net.Uri;
import android.os.Binder;
import android.os.Bundle;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Process;
import android.provider.ContactsContract;
import android.provider.DeviceConfig;
import android.provider.ContactsContract.CommonDataKinds.GroupMembership;
import android.provider.ContactsContract.Data;
import android.provider.ContactsContract.Groups;
import android.provider.ContactsContract.RawContacts;
import android.util.Log;
import java.io.File;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.ArrayList;
import java.util.Iterator;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;
import java.util.TreeSet;
import java.util.regex.Pattern;
import org.json.JSONArray;
import org.json.JSONObject;

final class ContactsVisibility {
    static final String AUTHORITY = "app.popcan.device.contacts";
    static final String PROVIDER_PACKAGE = "com.android.providers.contacts";
    static final int MAX_CONTACTS = 10000;
    static final int MAX_GROUPS = 500;
    private static final Pattern PACKAGE = Pattern.compile("[A-Za-z][A-Za-z0-9_]*(\\.[A-Za-z][A-Za-z0-9_]*)+");
    private static final int PER_USER = 100_000;

    private static Context ctx;
    private static Handler work;
    private static final Object lock = new Object();
    private static final Map<String, JSONObject> rules = new TreeMap<>();
    private static final Map<String, Integer> visibleCounts = new TreeMap<>();
    private static final Map<String, Integer> createdCounts = new TreeMap<>();
    private static volatile Bundle snapshot;
    private static volatile boolean computed;
    private static boolean hadRules;

    private ContactsVisibility() {}

    static void start(Context c) {
        ctx = c.getApplicationContext();
        disableIndexer();
        HandlerThread t = new HandlerThread("popcan-visibility");
        t.start();
        work = new Handler(t.getLooper());
        synchronized (lock) {
            load();
            publish(null, null, null);
        }
        IntentFilter f = new IntentFilter();
        f.addAction(Intent.ACTION_PACKAGE_ADDED);
        f.addAction(Intent.ACTION_PACKAGE_REMOVED);
        f.addAction(Intent.ACTION_PACKAGE_REPLACED);
        f.addDataScheme("package");
        ctx.registerReceiver(new BroadcastReceiver() {
            @Override
            public void onReceive(Context c, Intent i) {
                if (Intent.ACTION_PACKAGE_REMOVED.equals(i.getAction()) && !i.getBooleanExtra(Intent.EXTRA_REPLACING, false)) {
                    int uid = i.getIntExtra(Intent.EXTRA_UID, -1);
                    if (uid >= 0 && uid / PER_USER == 0 && ctx.getPackageManager().getPackagesForUid(uid) == null) forget(uid);
                }
                later(0);
            }
        }, f, null, work, Context.RECEIVER_NOT_EXPORTED);
    }

    private static void disableIndexer() {
        try {
            if (!"false".equals(DeviceConfig.getProperty("appsearch", "contacts_indexer_enabled"))) {
                DeviceConfig.setProperty("appsearch", "contacts_indexer_enabled", "false", true);
            }
        } catch (RuntimeException e) {
            Log.w(App.TAG, "contacts indexer: " + e);
        }
    }

    static void synced() {
        if (work == null) return;
        ctx.getContentResolver().registerContentObserver(ContactsContract.AUTHORITY_URI, true, new ContentObserver(work) {
            @Override
            public void onChange(boolean self) {
                later(300);
            }
        });
        later(0);
    }

    private static final Runnable recompute = () -> {
        try {
            compute();
        } catch (RuntimeException e) {
            Log.w(App.TAG, "contacts visibility: " + e);
        }
    };

    private static void later(long delayMs) {
        work.removeCallbacks(recompute);
        work.postDelayed(recompute, delayMs);
    }

    private static File store() {
        return new File(ctx.getFilesDir(), "contacts-visibility.json");
    }

    private static void load() {
        rules.clear();
        try {
            JSONObject o = new JSONObject(new String(Files.readAllBytes(store().toPath()), StandardCharsets.UTF_8));
            for (Iterator<String> it = o.keys(); it.hasNext();) {
                String pkg = it.next();
                rules.put(pkg, o.getJSONObject(pkg));
            }
        } catch (Exception e) {
            if (store().exists()) Log.w(App.TAG, "contacts visibility: " + e);
        }
    }

    private static void save() throws Exception {
        JSONObject o = new JSONObject();
        for (Map.Entry<String, JSONObject> e : rules.entrySet()) o.put(e.getKey(), e.getValue());
        File tmp = new File(ctx.getFilesDir(), "contacts-visibility.json.tmp");
        Files.write(tmp.toPath(), o.toString().getBytes(StandardCharsets.UTF_8));
        if (!tmp.renameTo(store())) throw new Server.Failure("internal", "cannot save contacts visibility");
    }

    static JSONObject set(JSONObject p) throws Exception {
        String pkg = p.optString("package", "");
        if (pkg.length() > 255 || !PACKAGE.matcher(pkg).matches()) throw new Server.Failure("bad_params", "package must be a package name");
        if (pkg.equals(ctx.getPackageName())) throw new Server.Failure("bad_params", "the system app always sees every contact");
        Integer providerUid = uid(PROVIDER_PACKAGE), uid = uid(pkg);
        if (providerUid != null && uid != null && providerUid.equals(uid)) {
            throw new Server.Failure("bad_params", pkg + " shares the contacts provider's uid and always sees every contact");
        }
        String mode = p.optString("mode", "");
        if (p.has("forgetCreated") && !(p.opt("forgetCreated") instanceof Boolean)) throw new Server.Failure("bad_params", "forgetCreated must be a boolean");
        JSONObject rule = new JSONObject().put("mode", mode);
        switch (mode) {
            case "all":
            case "none":
                if (p.has("contacts") || p.has("groups")) throw new Server.Failure("bad_params", "contacts and groups only go with mode some");
                break;
            case "some":
                rule.put("contacts", ids(p, "contacts", MAX_CONTACTS));
                rule.put("groups", ids(p, "groups", MAX_GROUPS));
                break;
            default:
                throw new Server.Failure("bad_params", "mode must be all, none or some");
        }
        synchronized (lock) {
            if (mode.equals("all")) rules.remove(pkg);
            else rules.put(pkg, rule);
            save();
        }
        if (p.optBoolean("forgetCreated") && uid != null) forget(uid);
        compute();
        return describe(pkg, rule);
    }

    private static JSONArray ids(JSONObject p, String key, int max) throws Server.Failure {
        if (!p.has(key)) return new JSONArray();
        JSONArray a = p.optJSONArray(key);
        if (a == null || a.length() > max) throw new Server.Failure("bad_params", key + " must be an array of at most " + max);
        TreeSet<String> seen = new TreeSet<>();
        JSONArray out = new JSONArray();
        for (int i = 0; i < a.length(); i++) {
            Object v = a.opt(i);
            String s = v instanceof String ? (String) v : "";
            if (s.isEmpty() || s.length() > Limits.ID || s.indexOf('\0') >= 0) throw new Server.Failure("bad_params", key + " must hold strings of 1 to " + Limits.ID + " characters");
            if (seen.add(s)) out.put(s);
        }
        return out;
    }

    static JSONObject list(JSONObject p) throws Exception {
        JSONArray apps = new JSONArray();
        synchronized (lock) {
            for (Map.Entry<String, JSONObject> e : rules.entrySet()) apps.put(describe(e.getKey(), e.getValue()));
        }
        return new JSONObject().put("apps", apps).put("ready", computed);
    }

    private static JSONObject describe(String pkg, JSONObject rule) throws Exception {
        JSONObject o = new JSONObject().put("package", pkg).put("mode", rule.getString("mode"));
        if (rule.getString("mode").equals("some")) {
            o.put("contacts", rule.optJSONArray("contacts") == null ? new JSONArray() : rule.getJSONArray("contacts"));
            o.put("groups", rule.optJSONArray("groups") == null ? new JSONArray() : rule.getJSONArray("groups"));
        }
        o.put("installed", uid(pkg) != null);
        synchronized (lock) {
            Integer n = visibleCounts.get(pkg);
            if (n != null) o.put("visible", n);
            Integer m = createdCounts.get(pkg);
            if (m != null) o.put("created", m);
        }
        return o;
    }

    private static Integer uid(String pkg) {
        return uid(ctx, pkg);
    }

    static Integer uid(Context c, String pkg) {
        try {
            return c.getPackageManager().getPackageUid(pkg, PackageManager.PackageInfoFlags.of(0));
        } catch (PackageManager.NameNotFoundException e) {
            return null;
        }
    }

    static synchronized void compute() {
        Map<String, JSONObject> copy;
        synchronized (lock) {
            copy = new TreeMap<>(rules);
        }
        if (copy.isEmpty()) {
            boolean notify;
            synchronized (lock) {
                notify = hadRules;
                hadRules = false;
                publish(Map.of(), Map.of(), null);
                computed = true;
            }
            if (notify) {
                try {
                    ctx.getContentResolver().call(ContactsContract.AUTHORITY_URI, "popcan_visibility_changed", null, null);
                } catch (RuntimeException e) {
                    Log.w(App.TAG, "contacts visibility: " + e);
                }
            }
            return;
        }
        Map<String, long[]> raws = new TreeMap<>(), groups = new TreeMap<>();
        Bundle made = created();
        for (Map.Entry<String, JSONObject> e : copy.entrySet()) {
            if (uid(e.getKey()) == null) continue;
            raws.put(e.getKey(), allowed(e.getKey(), e.getValue()));
            groups.put(e.getKey(), ownGroups(e.getKey()));
        }
        synchronized (lock) {
            hadRules = true;
            publish(raws, groups, made);
            computed = true;
        }
        try {
            ctx.getContentResolver().call(ContactsContract.AUTHORITY_URI, "popcan_visibility_changed", null, null);
        } catch (RuntimeException e) {
            Log.w(App.TAG, "contacts visibility: " + e);
        }
    }

    private static void publish(Map<String, long[]> raws, Map<String, long[]> groups, Bundle made) {
        TreeMap<Integer, TreeSet<Long>> byApp = new TreeMap<>(), groupsByApp = new TreeMap<>();
        visibleCounts.clear();
        createdCounts.clear();
        for (String pkg : rules.keySet()) {
            Integer uid = uid(pkg);
            if (uid == null) continue;
            int appId = uid % PER_USER;
            long[] mine = raws == null ? null : raws.get(pkg);
            TreeSet<Long> set = longs(mine), groupSet = longs(groups == null ? null : groups.get(pkg));
            if (mine != null) {
                long[] own = made == null ? null : made.getLongArray("raw:" + appId);
                TreeSet<Long> seen = new TreeSet<>(set);
                if (own != null) for (long r : own) seen.add(r);
                visibleCounts.put(pkg, seen.size());
                createdCounts.put(pkg, own == null ? 0 : own.length);
            }
            TreeSet<Long> prev = byApp.get(appId), prevGroups = groupsByApp.get(appId);
            if (prev != null) set.retainAll(prev);
            if (prevGroups != null) groupSet.retainAll(prevGroups);
            byApp.put(appId, set);
            groupsByApp.put(appId, groupSet);
        }
        Bundle b = new Bundle();
        b.putInt("uid", Process.myUid());
        b.putBoolean("ready", raws != null);
        int[] appIds = new int[byApp.size()];
        int i = 0;
        for (Map.Entry<Integer, TreeSet<Long>> e : byApp.entrySet()) {
            appIds[i++] = e.getKey();
            b.putLongArray("raw:" + e.getKey(), array(e.getValue()));
            b.putLongArray("group:" + e.getKey(), array(groupsByApp.get(e.getKey())));
        }
        b.putIntArray("appIds", appIds);
        snapshot = b;
    }

    private static TreeSet<Long> longs(long[] a) {
        TreeSet<Long> out = new TreeSet<>();
        if (a != null) for (long x : a) out.add(x);
        return out;
    }

    private static long[] array(TreeSet<Long> s) {
        long[] a = new long[s.size()];
        int j = 0;
        for (long r : s) a[j++] = r;
        return a;
    }

    static Bundle created() {
        try {
            return ctx.getContentResolver().call(ContactsContract.AUTHORITY_URI, "popcan_created_list", null, null);
        } catch (RuntimeException e) {
            Log.w(App.TAG, "created contacts: " + e);
            return null;
        }
    }

    static Map<Long, JSONArray> createdBy(Context c) {
        Map<Long, JSONArray> out = new TreeMap<>();
        Bundle b;
        try {
            b = c.getContentResolver().call(ContactsContract.AUTHORITY_URI, "popcan_created_list", null, null);
        } catch (RuntimeException e) {
            return out;
        }
        int[] apps = b == null ? null : b.getIntArray("appIds");
        if (apps == null) return out;
        for (int a : apps) {
            long[] raws = b.getLongArray("raw:" + a);
            String[] pkgs = c.getPackageManager().getPackagesForUid(a);
            if (raws == null || pkgs == null) continue;
            for (long r : raws) {
                JSONArray list = out.computeIfAbsent(r, k -> new JSONArray());
                for (String pkg : pkgs) list.put(pkg);
            }
        }
        return out;
    }

    private static void forget(int uid) {
        Bundle e = new Bundle();
        e.putInt("appId", uid % PER_USER);
        try {
            ctx.getContentResolver().call(ContactsContract.AUTHORITY_URI, "popcan_created_forget", null, e);
        } catch (RuntimeException ex) {
            Log.w(App.TAG, "forget created contacts: " + ex);
        }
    }

    private static long[] ownGroups(String pkg) {
        TreeSet<Long> out = new TreeSet<>();
        for (AuthenticatorDescription d : AccountManager.get(ctx).getAuthenticatorTypes()) {
            if (pkg.equals(d.packageName)) rawIds(Groups.CONTENT_URI, Groups._ID, Groups.ACCOUNT_TYPE + "=?", new String[] {d.type}, out);
        }
        return array(out);
    }

    private static long[] allowed(String pkg, JSONObject rule) {
        TreeSet<Long> out = new TreeSet<>();
        List<String> types = new ArrayList<>();
        for (AuthenticatorDescription d : AccountManager.get(ctx).getAuthenticatorTypes()) {
            if (pkg.equals(d.packageName)) types.add(d.type);
        }
        for (String type : types) {
            rawIds(RawContacts.CONTENT_URI, RawContacts._ID, RawContacts.ACCOUNT_TYPE + "=?", new String[] {type}, out);
        }
        if (rule.optString("mode").equals("some")) {
            JSONArray ids = rule.optJSONArray("contacts");
            for (List<String> chunk : chunks(ids)) {
                String[] args = new String[chunk.size() + 2];
                args[0] = Accounts.TYPE;
                args[1] = Accounts.NAME;
                for (int k = 0; k < chunk.size(); k++) args[k + 2] = chunk.get(k);
                rawIds(RawContacts.CONTENT_URI, RawContacts._ID, RawContacts.ACCOUNT_TYPE + "=? AND " + RawContacts.ACCOUNT_NAME + "=? AND "
                        + RawContacts.SOURCE_ID + " IN (" + marks(chunk.size()) + ")", args, out);
            }
            TreeSet<Long> groupIds = new TreeSet<>();
            for (List<String> chunk : chunks(rule.optJSONArray("groups"))) {
                String[] args = new String[chunk.size() + 2];
                args[0] = Accounts.TYPE;
                args[1] = Accounts.NAME;
                for (int k = 0; k < chunk.size(); k++) args[k + 2] = chunk.get(k);
                rawIds(Groups.CONTENT_URI, Groups._ID, Groups.ACCOUNT_TYPE + "=? AND " + Groups.ACCOUNT_NAME + "=? AND "
                        + Groups.SOURCE_ID + " IN (" + marks(chunk.size()) + ")", args, groupIds);
            }
            List<String> gids = new ArrayList<>();
            for (long g : groupIds) gids.add(String.valueOf(g));
            for (List<String> chunk : chunks(new JSONArray(gids))) {
                String[] args = new String[chunk.size() + 1];
                args[0] = GroupMembership.CONTENT_ITEM_TYPE;
                for (int k = 0; k < chunk.size(); k++) args[k + 1] = chunk.get(k);
                rawIds(Data.CONTENT_URI, Data.RAW_CONTACT_ID, Data.MIMETYPE + "=? AND " + GroupMembership.GROUP_ROW_ID + " IN (" + marks(chunk.size()) + ")", args, out);
            }
        }
        long[] a = new long[out.size()];
        int i = 0;
        for (long r : out) a[i++] = r;
        return a;
    }

    private static List<List<String>> chunks(JSONArray a) {
        List<List<String>> out = new ArrayList<>();
        if (a == null) return out;
        List<String> cur = new ArrayList<>();
        for (int i = 0; i < a.length(); i++) {
            cur.add(a.optString(i));
            if (cur.size() == 500) {
                out.add(cur);
                cur = new ArrayList<>();
            }
        }
        if (!cur.isEmpty()) out.add(cur);
        return out;
    }

    private static String marks(int n) {
        StringBuilder s = new StringBuilder();
        for (int i = 0; i < n; i++) s.append(i == 0 ? "?" : ",?");
        return s.toString();
    }

    private static void rawIds(Uri uri, String col, String where, String[] args, TreeSet<Long> out) {
        try (Cursor c = ctx.getContentResolver().query(uri, new String[] {col}, where, args, null)) {
            while (c != null && c.moveToNext()) if (!c.isNull(0)) out.add(c.getLong(0));
        }
    }

    public static class Provider extends ContentProvider {
        @Override
        public boolean onCreate() {
            return true;
        }

        @Override
        public Bundle call(String method, String arg, Bundle extras) {
            if (!"rules".equals(method)) return null;
            int caller = Binder.getCallingUid();
            Integer provider = uid(getContext(), PROVIDER_PACKAGE);
            boolean ok = caller == Process.myUid() || caller % PER_USER < Process.FIRST_APPLICATION_UID
                    || (provider != null && caller % PER_USER == provider % PER_USER);
            if (!ok) throw new SecurityException("only the contacts provider reads contacts visibility");
            Bundle b = snapshot;
            return b == null ? null : new Bundle(b);
        }

        @Override
        public Cursor query(Uri uri, String[] projection, String selection, String[] selectionArgs, String sortOrder) {
            return null;
        }

        @Override
        public String getType(Uri uri) {
            return null;
        }

        @Override
        public Uri insert(Uri uri, ContentValues values) {
            return null;
        }

        @Override
        public int delete(Uri uri, String selection, String[] selectionArgs) {
            return 0;
        }

        @Override
        public int update(Uri uri, ContentValues values, String selection, String[] selectionArgs) {
            return 0;
        }
    }
}
