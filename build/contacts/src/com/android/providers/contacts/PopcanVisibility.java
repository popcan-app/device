package com.android.providers.contacts;

import android.content.Context;
import android.content.res.AssetFileDescriptor;
import android.database.Cursor;
import android.database.sqlite.SQLiteDatabase;
import android.net.Uri;
import android.os.Binder;
import android.os.Bundle;
import android.os.Process;
import android.os.SystemClock;
import android.util.Log;
import android.util.SparseArray;
import java.io.FileNotFoundException;
import java.util.Arrays;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

public final class PopcanVisibility {
    static final String TAG = "PopcanVisibility";
    static final String FUNCTION = "popcan_visible";
    static final String CHANGED = "popcan_visibility_changed";
    static final Uri RULES = Uri.parse("content://app.popcan.device.contacts/visibility");
    static final long TTL_MS = 30_000;
    static final long RETRY_MS = 1_000;
    static final int PER_USER = 100_000;

    static final String[][] VIEWS = {
        {"view_contacts", "EXISTS (SELECT 1 FROM raw_contacts AS popcan_r WHERE popcan_r.contact_id = popcan_v._id AND " + FUNCTION + "(popcan_r._id))"},
        {"view_raw_contacts", FUNCTION + "(popcan_v._id)"},
        {"view_data", FUNCTION + "(popcan_v.raw_contact_id)"},
        {"view_raw_entities", FUNCTION + "(popcan_v._id)"},
        {"view_entities", FUNCTION + "(popcan_v.raw_contact_id)"},
        {"view_stream_items", FUNCTION + "(popcan_v.raw_contact_id)"},
        {"view_v1_people", FUNCTION + "(popcan_v._id)"},
        {"view_v1_organizations", FUNCTION + "(popcan_v.person)"},
        {"view_v1_contact_methods", FUNCTION + "(popcan_v.person)"},
        {"view_v1_phones", FUNCTION + "(popcan_v.person)"},
        {"view_v1_extensions", FUNCTION + "(popcan_v.person)"},
        {"view_v1_group_membership", FUNCTION + "(popcan_v.person)"},
        {"view_v1_photos", FUNCTION + "(popcan_v.person)"},
    };

    private static final ThreadLocal<Integer> pinned = new ThreadLocal<>();
    private static final Object lock = new Object();
    private static volatile Context context;
    private static volatile Rules rules;
    private static volatile boolean stale = true;
    private static volatile long fetchedAt;
    private static volatile long failedAt = -RETRY_MS;

    private PopcanVisibility() {}

    static final class Rules {
        final int systemAppId;
        final SparseArray<long[]> restricted = new SparseArray<>();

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
        return p.callStock(method, arg, extras);
    }

    public static AssetFileDescriptor openAssetFileLocal(ContactsProvider2 p, Uri uri, String mode) throws FileNotFoundException {
        boolean outer = pinned.get() == null;
        if (outer) pinned.set(Binder.getCallingUid());
        try {
            return p.openAssetFileLocalStock(uri, mode);
        } finally {
            if (outer) pinned.remove();
        }
    }

    public static void onConfigure(ContactsDatabaseHelper h, SQLiteDatabase db) {
        db.setCustomScalarFunction(FUNCTION, raw -> visible(db, raw) ? "1" : "0");
    }

    public static void onOpen(ContactsDatabaseHelper h, SQLiteDatabase db) {
        h.onOpenStock(db);
        for (String[] v : VIEWS) wrap(db, v[0], v[1]);
    }

    static void wrap(SQLiteDatabase db, String name, String filter) {
        String sql;
        try (Cursor c = db.rawQuery("SELECT sql FROM sqlite_master WHERE type='view' AND name=?", new String[] {name})) {
            sql = c.moveToFirst() ? c.getString(0) : null;
        }
        if (sql == null || sql.contains(FUNCTION + "(")) return;
        Matcher m = Pattern.compile("^\\s*CREATE\\s+VIEW\\s+(?:IF\\s+NOT\\s+EXISTS\\s+)?[`\"\\[]?" + Pattern.quote(name) + "[`\"\\]]?\\s+AS\\s+(.*?)[\\s;]*$",
                Pattern.CASE_INSENSITIVE | Pattern.DOTALL).matcher(sql);
        if (!m.matches()) {
            Log.wtf(TAG, "cannot read the definition of " + name);
            return;
        }
        db.beginTransaction();
        try {
            db.execSQL("DROP VIEW " + name);
            db.execSQL("CREATE VIEW " + name + " AS SELECT * FROM (" + m.group(1) + ") AS popcan_v WHERE " + filter);
            db.rawQuery("SELECT * FROM " + name + " LIMIT 0", null).close();
            db.setTransactionSuccessful();
        } catch (RuntimeException e) {
            Log.wtf(TAG, "cannot filter " + name, e);
        } finally {
            db.endTransaction();
        }
    }

    static boolean visible(SQLiteDatabase db, String raw) {
        if (db.inTransaction()) return true;
        Integer p = pinned.get();
        int uid = p != null ? p : Binder.getCallingUid();
        int appId = appId(uid);
        if (appId < Process.FIRST_APPLICATION_UID || appId == appId(Process.myUid())) return true;
        if (Process.myUid() / PER_USER != 0) return true;
        Rules r = rules();
        if (r == null) return false;
        if (appId == r.systemAppId) return true;
        long[] allowed = r.restricted.get(appId);
        if (allowed == null) return true;
        if (raw == null) return false;
        try {
            return Arrays.binarySearch(allowed, Long.parseLong(raw)) >= 0;
        } catch (NumberFormatException e) {
            return false;
        }
    }

    static int appId(int uid) {
        return uid < 0 ? -1 : uid % PER_USER;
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
                    for (int a : appIds) {
                        long[] raws = b.getLongArray("raw:" + a);
                        long[] sorted = raws == null ? new long[0] : raws.clone();
                        Arrays.sort(sorted);
                        next.restricted.put(a, sorted);
                    }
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
}
