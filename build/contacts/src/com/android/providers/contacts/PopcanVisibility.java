package com.android.providers.contacts;

import android.content.ContentValues;
import android.content.Context;
import android.content.res.AssetFileDescriptor;
import android.database.Cursor;
import android.database.CursorWrapper;
import android.database.DatabaseUtils;
import android.database.MatrixCursor;
import android.database.sqlite.SQLiteDatabase;
import android.net.Uri;
import android.os.Binder;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.os.Process;
import android.os.SystemClock;
import android.util.Log;
import android.util.SparseArray;
import java.io.FileNotFoundException;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Set;
import java.util.TreeMap;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

public final class PopcanVisibility {
    static final String TAG = "PopcanVisibility";
    static final String FUNCTION = "popcan_visible";
    static final String FUNCTION_RAW = "popcan_visible_raw";
    static final String GROUP = "popcan_group";
    static final String GROUP_WRITE = "popcan_group_write";
    static final String APP = "popcan_app";
    static final String CHANGED = "popcan_visibility_changed";
    static final String CREATED_LIST = "popcan_created_list";
    static final String CREATED_FORGET = "popcan_created_forget";
    static final Uri RULES = Uri.parse("content://app.popcan.device.contacts/visibility");
    static final Uri RAW_CONTACTS = Uri.parse("content://com.android.contacts/raw_contacts");
    static final Uri CONTACTS = Uri.parse("content://com.android.contacts/contacts");
    static final String MEMBERSHIP = "vnd.android.cursor.item/group_membership";
    static final long TTL_MS = 30_000;
    static final long RETRY_MS = 1_000;
    static final int PER_USER = 100_000;
    static final int RAW = 0;
    static final int GROUPS = 1;
    static final int AGGREGATION_MODE_SUSPENDED = 2;
    static final int AGGREGATION_MODE_DISABLED = 3;
    static final Set<String> CONTACT_OPTIONS = Set.of("starred", "pinned", "custom_ringtone", "send_to_voicemail", "times_contacted", "last_time_contacted");
    static final Set<String> CALL_LOG_CACHED = Set.of("name", "numbertype", "numberlabel", "lookup_uri", "matched_number", "normalized_number",
            "photo_id", "photo_uri", "formatted_number");
    static final Set<String> SETTINGS_COUNTS = Set.of("summ_count", "summ_phones");

    static String raw(String col, String fn) {
        return created(col, fn, RAW);
    }

    static String group(String col, String fn) {
        return created(col, fn, GROUPS);
    }

    private static String created(String col, String fn, int kind) {
        return "(" + fn + "(" + col + ") OR EXISTS (SELECT 1 FROM popcan_created AS popcan_c WHERE popcan_c.kind = " + kind
                + " AND popcan_c.row_id = " + col + " AND popcan_c.app_id = CAST(" + APP + "(0) AS INTEGER)))";
    }

    static String membership(String mimetype, String data1) {
        return "(" + mimetype + " IS NOT '" + MEMBERSHIP + "' OR " + group(data1, GROUP) + ")";
    }

    static final String[][] VIEWS = {
        {"view_contacts", "EXISTS (SELECT 1 FROM raw_contacts AS popcan_r WHERE popcan_r.contact_id = popcan_v._id AND " + raw("popcan_r._id", FUNCTION) + ")"},
        {"view_raw_contacts", raw("popcan_v._id", FUNCTION_RAW)},
        {"view_data", raw("popcan_v.raw_contact_id", FUNCTION) + " AND " + membership("popcan_v.mimetype", "popcan_v.data1")},
        {"view_raw_entities", raw("popcan_v._id", FUNCTION) + " AND " + membership("popcan_v.mimetype", "popcan_v.data1")},
        {"view_entities", raw("popcan_v.raw_contact_id", FUNCTION) + " AND " + membership("popcan_v.mimetype", "popcan_v.data1")},
        {"view_stream_items", raw("popcan_v.raw_contact_id", FUNCTION)},
        {"view_groups", group("popcan_v._id", GROUP)},
        {"view_v1_people", raw("popcan_v._id", FUNCTION)},
        {"view_v1_organizations", raw("popcan_v.person", FUNCTION)},
        {"view_v1_contact_methods", raw("popcan_v.person", FUNCTION)},
        {"view_v1_phones", raw("popcan_v.person", FUNCTION)},
        {"view_v1_extensions", raw("popcan_v.person", FUNCTION)},
        {"view_v1_group_membership", raw("popcan_v.person", FUNCTION) + " AND " + group("popcan_v.group_id", GROUP)},
        {"view_v1_photos", raw("popcan_v.person", FUNCTION)},
        {"view_v1_groups", group("popcan_v._id", GROUP)},
    };

    static final String MEMBERSHIP_ID = "(SELECT _id FROM mimetypes WHERE mimetype = '" + MEMBERSHIP + "')";
    static final String[][] TRIGGERS = {
        {"popcan_raw_created", "AFTER INSERT ON raw_contacts WHEN CAST(" + APP + "(0) AS INTEGER) >= 0 BEGIN "
                + "INSERT OR IGNORE INTO popcan_created VALUES (" + RAW + ", NEW._id, CAST(" + APP + "(0) AS INTEGER)); END"},
        {"popcan_raw_deleted", "AFTER DELETE ON raw_contacts BEGIN DELETE FROM popcan_created WHERE kind = " + RAW + " AND row_id = OLD._id; END"},
        {"popcan_group_created", "AFTER INSERT ON groups WHEN CAST(" + APP + "(0) AS INTEGER) >= 0 BEGIN "
                + "INSERT OR IGNORE INTO popcan_created VALUES (" + GROUPS + ", NEW._id, CAST(" + APP + "(0) AS INTEGER)); END"},
        {"popcan_group_deleted", "AFTER DELETE ON groups BEGIN DELETE FROM popcan_created WHERE kind = " + GROUPS + " AND row_id = OLD._id; END"},
        {"popcan_membership_insert", "BEFORE INSERT ON data WHEN NEW.mimetype_id = " + MEMBERSHIP_ID + " AND NOT "
                + group("NEW.data1", GROUP_WRITE) + " BEGIN SELECT RAISE(IGNORE); END"},
        {"popcan_membership_update", "BEFORE UPDATE OF data1, mimetype_id ON data WHEN NEW.mimetype_id = " + MEMBERSHIP_ID + " AND NOT "
                + group("NEW.data1", GROUP_WRITE) + " BEGIN SELECT RAISE(IGNORE); END"},
    };

    private static final ThreadLocal<Integer> pinned = new ThreadLocal<>();
    private static final ThreadLocal<int[]> depth = ThreadLocal.withInitial(() -> new int[2]);
    private static final Object lock = new Object();
    private static volatile Context context;
    private static volatile SQLiteDatabase mainDb;
    private static volatile Rules rules;
    private static volatile boolean stale = true;
    private static volatile long fetchedAt;
    private static volatile long failedAt = -RETRY_MS;

    private PopcanVisibility() {}

    static final class Access {
        static final Access NONE = new Access(new long[0], new long[0]);
        final long[] raws;
        final long[] groups;

        Access(long[] raws, long[] groups) {
            this.raws = raws;
            this.groups = groups;
        }
    }

    static final class Rules {
        final int systemAppId;
        final SparseArray<Access> restricted = new SparseArray<>();

        Rules(int systemAppId) {
            this.systemAppId = systemAppId;
        }
    }

    public static boolean onCreate(ContactsProvider2 p) {
        if (context == null) context = p.getContext();
        return p.onCreateStock();
    }

    public static Bundle call(ContactsProvider2 p, String method, String arg, Bundle extras) {
        if (CHANGED.equals(method)) {
            stale = true;
            return Bundle.EMPTY;
        }
        int uid = Binder.getCallingUid();
        if (CREATED_LIST.equals(method)) {
            requireSystemApp(uid);
            return createdList();
        }
        if (CREATED_FORGET.equals(method)) {
            requireSystemApp(uid);
            SQLiteDatabase db = mainDb;
            if (db != null && extras != null) db.execSQL("DELETE FROM popcan_created WHERE app_id = ?", new Object[] {extras.getInt("appId", -1)});
            return Bundle.EMPTY;
        }
        if ("undemote".equals(method) && access(uid) != null) {
            Long id = number(arg);
            if (id != null && !wholeContact(uid, id)) return null;
        }
        return p.callStock(method, arg, extras);
    }

    public static AssetFileDescriptor openAssetFileLocal(ContactsProvider2 p, Uri uri, String mode) throws FileNotFoundException {
        boolean outer = pinned.get() == null;
        int uid = outer ? Binder.getCallingUid() : pinned.get();
        if (mode != null && mode.contains("w") && access(uid) != null) {
            List<String> s = uri.getPathSegments();
            Long id = s.size() == 3 && s.get(0).equals("raw_contacts") && s.get(2).equals("display_photo") ? number(s.get(1)) : null;
            if (id != null && !canWrite(uid, RAW, id)) throw new FileNotFoundException(uri.toString());
        }
        if (outer) pinned.set(uid);
        try {
            return p.openAssetFileLocalStock(uri, mode);
        } finally {
            if (outer) pinned.remove();
        }
    }

    public static Cursor query(ContactsProvider2 p, Uri uri, String[] projection, String selection, String[] args, String sort, CancellationSignal cancel) {
        int uid = callerUid();
        if (access(uid) == null) return p.queryStock(uri, projection, selection, args, sort, cancel);
        int[] d = depth.get();
        d[0]++;
        try {
            Cursor c = p.queryStock(uri, projection, selection, args, sort, cancel);
            if (c == null) return null;
            List<String> s = uri.getPathSegments();
            String head = s.isEmpty() ? "" : s.get(0);
            if (head.equals("contacts") && s.size() >= 2 && s.get(1).equals("group")) return copy(c, x -> false);
            if (head.equals("aggregation_exceptions")) {
                int a = c.getColumnIndex("raw_contact_id1"), b = c.getColumnIndex("raw_contact_id2");
                return copy(c, x -> (a < 0 || canWrite(uid, RAW, x.getLong(a))) && (b < 0 || canWrite(uid, RAW, x.getLong(b))));
            }
            if (head.equals("settings")) c = new Masked(c, SETTINGS_COUNTS, 0L);
            SQLiteDatabase db = mainDb;
            if (db != null && db.inTransaction()) return copy(c, x -> true);
            return c;
        } finally {
            d[0]--;
        }
    }

    public static Uri insertInTransaction(ContactsProvider2 p, Uri uri, ContentValues values) {
        int uid = callerUid();
        if (access(uid) == null) return p.insertInTransactionStock(uri, values);
        int[] d = depth.get();
        d[1]++;
        try {
            if (!insertAllowed(uid, uri, values)) return null;
            List<String> s = uri.getPathSegments();
            if (s.size() == 1 && s.get(0).equals("raw_contacts")) {
                Integer mode = values.getAsInteger("aggregation_mode");
                if (mode == null || mode != AGGREGATION_MODE_DISABLED) values.put("aggregation_mode", AGGREGATION_MODE_SUSPENDED);
            }
            return p.insertInTransactionStock(uri, values);
        } finally {
            d[1]--;
        }
    }

    public static int updateInTransaction(ContactsProvider2 p, Uri uri, ContentValues values, String selection, String[] args) {
        int uid = callerUid();
        if (access(uid) == null) return p.updateInTransactionStock(uri, values, selection, args);
        int[] d = depth.get();
        d[1]++;
        try {
            List<String> s = uri.getPathSegments();
            String head = s.isEmpty() ? "" : s.get(0);
            if ((head.equals("raw_contacts") || head.equals("people")) && s.size() == 2) {
                Long id = number(s.get(1));
                if (id != null && !canWrite(uid, RAW, id)) return 0;
            }
            if (head.equals("groups") && s.size() == 2) {
                Long id = number(s.get(1));
                if (id != null && !canWrite(uid, GROUPS, id)) return 0;
            }
            if (head.equals("aggregation_exceptions")) {
                Long a = values.getAsLong("raw_contact_id1"), b = values.getAsLong("raw_contact_id2");
                if ((a != null && !canWrite(uid, RAW, a)) || (b != null && !canWrite(uid, RAW, b))) return 0;
            }
            if (head.equals("contacts")) {
                if (s.size() == 1) {
                    int n = 0;
                    for (long id : contactIds(p, CONTACTS, selection, args)) n += options(p, uid, rebase(CONTACTS, id, uri), id, values, null, null);
                    return n;
                }
                Long id = contact(p, s, uri);
                if (id != null) return id < 0 ? 0 : options(p, uid, uri, id, values, selection, args);
            }
            return p.updateInTransactionStock(uri, values, selection, args);
        } finally {
            d[1]--;
        }
    }

    public static int deleteInTransaction(ContactsProvider2 p, Uri uri, String selection, String[] args) {
        int uid = callerUid();
        if (access(uid) == null) return p.deleteInTransactionStock(uri, selection, args);
        int[] d = depth.get();
        d[1]++;
        try {
            List<String> s = uri.getPathSegments();
            String head = s.isEmpty() ? "" : s.get(0);
            if ((head.equals("raw_contacts") || head.equals("people")) && s.size() == 2) {
                Long id = number(s.get(1));
                if (id != null && !canWrite(uid, RAW, id)) return 0;
            }
            if (head.equals("groups") && s.size() == 2) {
                Long id = number(s.get(1));
                if (id != null && !canWrite(uid, GROUPS, id)) return 0;
            }
            if (head.equals("contacts")) {
                if (s.size() == 2 && s.get(1).equals("delete_usage")) return 0;
                Long id = contact(p, s, uri);
                if (id != null) {
                    if (id < 0) return 0;
                    List<Long> mine = new ArrayList<>();
                    long[] all = rawsOf(id, mine, uid);
                    if (mine.isEmpty()) return 0;
                    if (mine.size() == all.length) return p.deleteInTransactionStock(uri, selection, args);
                    int n = 0;
                    for (long r : mine) n += p.deleteInTransactionStock(rebase(RAW_CONTACTS, r, uri), null, null);
                    return n > 0 ? 1 : 0;
                }
            }
            return p.deleteInTransactionStock(uri, selection, args);
        } finally {
            d[1]--;
        }
    }

    public static int updateRawContacts(ContactsProvider2 p, ContentValues values, String selection, String[] args, boolean sync, boolean applyDefault) {
        if (access(callerUid()) != null) selection = DatabaseUtils.concatenateWhere(selection, raw("_id", FUNCTION));
        return p.updateRawContactsStock(values, selection, args, sync, applyDefault);
    }

    public static int deleteRawContact(ContactsProvider2 p, long rawContactId, long contactId, boolean sync) {
        int uid = callerUid();
        if (access(uid) != null && !canWrite(uid, RAW, rawContactId)) return 0;
        return p.deleteRawContactStock(rawContactId, contactId, sync);
    }

    public static Cursor query(CallLogProvider p, Uri uri, String[] projection, String selection, String[] args, String sort) {
        if (context == null) context = p.getContext();
        Cursor c = p.queryStock(uri, projection, selection, args, sort);
        if (c == null || access(Binder.getCallingUid()) == null) return c;
        return new Masked(c, CALL_LOG_CACHED, null);
    }

    public static void onConfigure(ContactsDatabaseHelper h, SQLiteDatabase db) {
        String path = db.getPath();
        if (path != null && path.endsWith("/contacts2.db")) mainDb = db;
        db.setCustomScalarFunction(FUNCTION, x -> read(db, x, false, RAW));
        db.setCustomScalarFunction(FUNCTION_RAW, x -> read(db, x, true, RAW));
        db.setCustomScalarFunction(GROUP, x -> read(db, x, false, GROUPS));
        db.setCustomScalarFunction(GROUP_WRITE, x -> allowed(callerUid(), GROUPS, x) ? "1" : "0");
        db.setCustomScalarFunction(APP, x -> String.valueOf(creator(callerUid())));
    }

    public static void onOpen(ContactsDatabaseHelper h, SQLiteDatabase db) {
        h.onOpenStock(db);
        db.beginTransaction();
        try {
            db.execSQL("CREATE TABLE IF NOT EXISTS popcan_created (kind INTEGER NOT NULL, row_id INTEGER NOT NULL, app_id INTEGER NOT NULL,"
                    + " PRIMARY KEY (kind, row_id, app_id)) WITHOUT ROWID");
            for (String[] t : TRIGGERS) {
                db.execSQL("DROP TRIGGER IF EXISTS " + t[0]);
                db.execSQL("CREATE TRIGGER " + t[0] + " " + t[1]);
            }
            db.setTransactionSuccessful();
        } catch (RuntimeException e) {
            Log.wtf(TAG, "cannot create the write guards", e);
        } finally {
            db.endTransaction();
        }
        for (String[] v : VIEWS) wrap(db, v[0], v[1]);
    }

    static void wrap(SQLiteDatabase db, String name, String filter) {
        String sql;
        try (Cursor c = db.rawQuery("SELECT sql FROM sqlite_master WHERE type='view' AND name=?", new String[] {name})) {
            sql = c.moveToFirst() ? c.getString(0) : null;
        }
        if (sql == null) return;
        Matcher m = Pattern.compile("^\\s*CREATE\\s+VIEW\\s+(?:IF\\s+NOT\\s+EXISTS\\s+)?[`\"\\[]?" + Pattern.quote(name) + "[`\"\\]]?\\s+AS\\s+(.*?)[\\s;]*$",
                Pattern.CASE_INSENSITIVE | Pattern.DOTALL).matcher(sql);
        if (!m.matches()) {
            Log.wtf(TAG, "cannot read the definition of " + name);
            return;
        }
        String body = m.group(1);
        String prefix = "SELECT * FROM (", suffix = ") AS popcan_v WHERE ";
        int cut = body.lastIndexOf(suffix);
        if (body.startsWith(prefix) && cut > 0) {
            if (body.substring(cut + suffix.length()).equals(filter)) return;
            body = body.substring(prefix.length(), cut);
        }
        db.beginTransaction();
        try {
            db.execSQL("DROP VIEW " + name);
            db.execSQL("CREATE VIEW " + name + " AS " + prefix + body + suffix + filter);
            db.rawQuery("SELECT * FROM " + name + " LIMIT 0", null).close();
            db.setTransactionSuccessful();
        } catch (RuntimeException e) {
            Log.wtf(TAG, "cannot filter " + name, e);
        } finally {
            db.endTransaction();
        }
    }

    static String read(SQLiteDatabase db, String id, boolean rawView, int kind) {
        if (db.inTransaction()) {
            int[] d = depth.get();
            if (d[0] == 0 && (rawView || d[1] == 0)) return "1";
        }
        return allowed(callerUid(), kind, id) ? "1" : "0";
    }

    static boolean allowed(int uid, int kind, String id) {
        Access a = access(uid);
        if (a == null) return true;
        Long n = number(id);
        return n != null && Arrays.binarySearch(kind == RAW ? a.raws : a.groups, n) >= 0;
    }

    static boolean canWrite(int uid, int kind, long id) {
        Access a = access(uid);
        if (a == null || Arrays.binarySearch(kind == RAW ? a.raws : a.groups, id) >= 0) return true;
        SQLiteDatabase db = mainDb;
        if (db == null) return false;
        try (Cursor c = db.rawQuery("SELECT 1 FROM popcan_created WHERE kind = ? AND row_id = ? AND app_id = ?",
                new String[] {String.valueOf(kind), String.valueOf(id), String.valueOf(appId(uid))})) {
            return c.moveToFirst();
        }
    }

    static boolean insertAllowed(int uid, Uri uri, ContentValues values) {
        List<String> s = uri.getPathSegments();
        if (s.size() >= 3 && (s.get(0).equals("raw_contacts") || s.get(0).equals("people"))) {
            Long id = number(s.get(1));
            if (id != null && !canWrite(uid, RAW, id)) return false;
        }
        Long raw = values.getAsLong("raw_contact_id");
        if (raw != null && !canWrite(uid, RAW, raw)) return false;
        Long data = values.getAsLong("presence_data_id");
        if (data != null && !ownerAllowed(uid, "SELECT raw_contact_id FROM data WHERE _id = ?", data)) return false;
        Long item = s.size() >= 3 && s.get(0).equals("stream_items") ? number(s.get(1)) : values.getAsLong("stream_item_id");
        return item == null || ownerAllowed(uid, "SELECT raw_contact_id FROM stream_items WHERE _id = ?", item);
    }

    static boolean ownerAllowed(int uid, String sql, long id) {
        SQLiteDatabase db = mainDb;
        if (db == null) return false;
        try (Cursor c = db.rawQuery(sql, new String[] {String.valueOf(id)})) {
            return !c.moveToFirst() || c.isNull(0) || canWrite(uid, RAW, c.getLong(0));
        }
    }

    static Long contact(ContactsProvider2 p, List<String> s, Uri uri) {
        if (s.size() == 2) return number(s.get(1));
        if ((s.size() == 3 || s.size() == 4) && s.get(1).equals("lookup")) {
            long[] ids = contactIds(p, uri, null, null);
            return ids.length == 0 ? -1L : ids[0];
        }
        return null;
    }

    static long[] contactIds(ContactsProvider2 p, Uri uri, String selection, String[] args) {
        try (Cursor c = p.query(uri, new String[] {"_id"}, selection, args, null, null)) {
            long[] out = new long[c == null ? 0 : c.getCount()];
            for (int i = 0; c != null && c.moveToNext(); i++) out[i] = c.getLong(0);
            return out;
        }
    }

    static long[] rawsOf(long contactId, List<Long> mine, int uid) {
        SQLiteDatabase db = mainDb;
        if (db == null) return new long[0];
        List<Long> all = new ArrayList<>();
        try (Cursor c = db.rawQuery("SELECT _id FROM raw_contacts WHERE contact_id = ? AND deleted = 0", new String[] {String.valueOf(contactId)})) {
            while (c.moveToNext()) all.add(c.getLong(0));
        }
        long[] out = new long[all.size()];
        for (int i = 0; i < out.length; i++) {
            out[i] = all.get(i);
            if (canWrite(uid, RAW, out[i])) mine.add(out[i]);
        }
        return out;
    }

    static boolean wholeContact(int uid, long contactId) {
        List<Long> mine = new ArrayList<>();
        long[] all = rawsOf(contactId, mine, uid);
        return !mine.isEmpty() && mine.size() == all.length;
    }

    static int options(ContactsProvider2 p, int uid, Uri uri, long contactId, ContentValues values, String selection, String[] args) {
        List<Long> mine = new ArrayList<>();
        long[] all = rawsOf(contactId, mine, uid);
        if (mine.isEmpty()) return 0;
        if (mine.size() == all.length) return p.updateInTransactionStock(uri, values, selection, args);
        ContentValues v = new ContentValues();
        for (String k : values.keySet()) {
            if (!CONTACT_OPTIONS.contains(k)) continue;
            Object o = values.get(k);
            if (o == null) v.putNull(k);
            else if (o instanceof Boolean b) v.put(k, b);
            else if (o instanceof Number n) v.put(k, n.longValue());
            else v.put(k, o.toString());
        }
        if (v.isEmpty()) return 0;
        int n = 0;
        for (long r : mine) n += p.updateInTransactionStock(rebase(RAW_CONTACTS, r, uri), new ContentValues(v), null, null);
        return n > 0 ? 1 : 0;
    }

    static Uri rebase(Uri base, long id, Uri from) {
        return base.buildUpon().appendPath(String.valueOf(id)).encodedQuery(from.getEncodedQuery()).build();
    }

    static void requireSystemApp(int uid) {
        Rules r = rules();
        int a = appId(uid);
        if (a != appId(Process.myUid()) && (r == null || a != r.systemAppId)) throw new SecurityException("only the system app reads created contacts");
    }

    static Bundle createdList() {
        Bundle b = new Bundle();
        SQLiteDatabase db = mainDb;
        TreeMap<Integer, List<long[]>> byApp = new TreeMap<>();
        if (db != null) {
            try (Cursor c = db.rawQuery("SELECT app_id, kind, row_id FROM popcan_created ORDER BY app_id, kind, row_id", null)) {
                while (c.moveToNext()) byApp.computeIfAbsent(c.getInt(0), k -> new ArrayList<>()).add(new long[] {c.getInt(1), c.getLong(2)});
            }
        }
        int[] apps = new int[byApp.size()];
        int i = 0;
        for (var e : byApp.entrySet()) {
            apps[i++] = e.getKey();
            for (int kind : new int[] {RAW, GROUPS}) {
                long[] ids = e.getValue().stream().filter(x -> x[0] == kind).mapToLong(x -> x[1]).toArray();
                b.putLongArray((kind == RAW ? "raw:" : "group:") + e.getKey(), ids);
            }
        }
        b.putIntArray("appIds", apps);
        return b;
    }

    static int callerUid() {
        Integer p = pinned.get();
        return p != null ? p : Binder.getCallingUid();
    }

    static int creator(int uid) {
        int appId = appId(uid);
        if (appId < Process.FIRST_APPLICATION_UID || appId == appId(Process.myUid()) || Process.myUid() / PER_USER != 0) return -1;
        Rules r = rules();
        return r != null && appId == r.systemAppId ? -1 : appId;
    }

    static Access access(int uid) {
        int appId = appId(uid);
        if (appId < Process.FIRST_APPLICATION_UID || appId == appId(Process.myUid())) return null;
        if (Process.myUid() / PER_USER != 0) return null;
        Rules r = rules();
        if (r == null) return Access.NONE;
        if (appId == r.systemAppId) return null;
        return r.restricted.get(appId);
    }

    static Long number(String s) {
        if (s == null) return null;
        try {
            return Long.parseLong(s.trim());
        } catch (NumberFormatException e) {
            return null;
        }
    }

    static int appId(int uid) {
        return uid < 0 ? -1 : uid % PER_USER;
    }

    interface Keep {
        boolean test(Cursor c);
    }

    static Cursor copy(Cursor c, Keep keep) {
        try {
            String[] cols = c.getColumnNames();
            MatrixCursor m = new MatrixCursor(cols);
            while (c.moveToNext()) {
                if (!keep.test(c)) continue;
                Object[] row = new Object[cols.length];
                for (int i = 0; i < cols.length; i++) {
                    switch (c.getType(i)) {
                        case Cursor.FIELD_TYPE_INTEGER -> row[i] = c.getLong(i);
                        case Cursor.FIELD_TYPE_FLOAT -> row[i] = c.getDouble(i);
                        case Cursor.FIELD_TYPE_STRING -> row[i] = c.getString(i);
                        case Cursor.FIELD_TYPE_BLOB -> row[i] = c.getBlob(i);
                        default -> row[i] = null;
                    }
                }
                m.addRow(row);
            }
            m.setExtras(c.getExtras());
            return m;
        } finally {
            c.close();
        }
    }

    static final class Masked extends CursorWrapper {
        private final boolean[] masked;
        private final Long value;

        Masked(Cursor c, Set<String> columns, Long value) {
            super(c);
            String[] names = c.getColumnNames();
            masked = new boolean[names.length];
            for (int i = 0; i < names.length; i++) masked[i] = columns.contains(names[i]);
            this.value = value;
        }

        private boolean m(int i) {
            return i >= 0 && i < masked.length && masked[i];
        }

        @Override
        public int getType(int i) {
            return m(i) ? (value == null ? FIELD_TYPE_NULL : FIELD_TYPE_INTEGER) : super.getType(i);
        }

        @Override
        public boolean isNull(int i) {
            return m(i) ? value == null : super.isNull(i);
        }

        @Override
        public String getString(int i) {
            return m(i) ? (value == null ? null : String.valueOf(value)) : super.getString(i);
        }

        @Override
        public byte[] getBlob(int i) {
            return m(i) ? null : super.getBlob(i);
        }

        @Override
        public long getLong(int i) {
            return m(i) ? (value == null ? 0 : value) : super.getLong(i);
        }

        @Override
        public int getInt(int i) {
            return m(i) ? (int) getLong(i) : super.getInt(i);
        }

        @Override
        public short getShort(int i) {
            return m(i) ? (short) getLong(i) : super.getShort(i);
        }

        @Override
        public double getDouble(int i) {
            return m(i) ? getLong(i) : super.getDouble(i);
        }

        @Override
        public float getFloat(int i) {
            return m(i) ? getLong(i) : super.getFloat(i);
        }
    }

    static Rules rules() {
        long now = SystemClock.elapsedRealtime();
        Rules r = rules;
        if (r != null && !stale && now - fetchedAt < TTL_MS) return r;
        synchronized (lock) {
            r = rules;
            if (r != null && !stale && now - fetchedAt < TTL_MS) return r;
            if (now - failedAt < RETRY_MS) return r;
            Context c = context;
            if (c == null) return r;
            long id = Binder.clearCallingIdentity();
            try {
                stale = false;
                Bundle b = c.getContentResolver().call(RULES, "rules", null, null);
                if (b == null) throw new IllegalStateException("no rules");
                Rules next = new Rules(appId(b.getInt("uid", -1)));
                int[] appIds = b.getIntArray("appIds");
                if (appIds != null) {
                    for (int a : appIds) next.restricted.put(a, new Access(sorted(b.getLongArray("raw:" + a)), sorted(b.getLongArray("group:" + a))));
                }
                rules = next;
                fetchedAt = now;
                return next;
            } catch (RuntimeException e) {
                stale = true;
                failedAt = now;
                Log.w(TAG, "rules: " + e);
                return r;
            } finally {
                Binder.restoreCallingIdentity(id);
            }
        }
    }

    static long[] sorted(long[] a) {
        long[] out = a == null ? new long[0] : a.clone();
        Arrays.sort(out);
        return out;
    }
}
