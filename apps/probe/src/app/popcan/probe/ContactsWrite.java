package app.popcan.probe;

import android.content.ContentProviderOperation;
import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.net.Uri;
import android.provider.CallLog;
import android.util.Log;
import java.io.OutputStream;
import java.util.ArrayList;
import java.util.List;
import java.util.TreeSet;

final class ContactsWrite {
    private static final String TAG = "PopcanProbe";
    private static final String AUTH = "com.android.contacts";
    private static final Uri RAW = Uri.parse("content://com.android.contacts/raw_contacts");
    private static final Uri CONTACTS = Uri.parse("content://com.android.contacts/contacts");
    private static final Uri DATA = Uri.parse("content://com.android.contacts/data");
    private static final Uri GROUPS = Uri.parse("content://com.android.contacts/groups");
    private static final String PHONE = "vnd.android.cursor.item/phone_v2";
    private static final String NAME = "vnd.android.cursor.item/name";
    private static final String MEMBERSHIP = "vnd.android.cursor.item/group_membership";

    private final ContentResolver cr;
    private final String id;
    private int hits;

    private ContactsWrite(Context c, String id) {
        cr = c.getContentResolver();
        this.id = id;
    }

    static void run(Context c, String id, int max, String hidden, String hiddenPhone, String label, String name) {
        new Thread(() -> {
            ContactsWrite w = new ContactsWrite(c, id);
            try {
                w.all(max, hidden, hiddenPhone, label, name);
            } catch (Exception e) {
                w.log("error " + e);
            }
            w.log("done");
        }).start();
    }

    private void log(String s) {
        Log.i(TAG, "PROBE cw " + id + " " + s);
    }

    private void all(int max, String hidden, String hiddenPhone, String label, String name) throws Exception {
        TreeSet<Long> raws = ids(RAW), contacts = ids(CONTACTS), data = ids(DATA), groups = ids(GROUPS);
        log("visible raws=" + raws.size() + " contacts=" + contacts.size() + " data=" + data.size() + " groups=" + groups.size());
        long mine = raws.isEmpty() ? -1 : raws.first();
        List<Long> unseen = new ArrayList<>();
        for (long i = 1; i <= max; i++) {
            if (!raws.contains(i)) {
                unseen.add(i);
                hit("raw-update", i, cr.update(withId(RAW, i), values("starred", 1, "custom_ringtone", "content://popcan/probe"), null, null));
                hit("raw-delete", i, cr.delete(withId(RAW, i), null, null));
                hit("data-insert", i, insert(DATA, values("raw_contact_id", i, "mimetype", PHONE, "data1", "+1 555 0199")));
                hit("raw-data-insert", i, insert(withId(RAW, i).buildUpon().appendPath("data").build(), values("mimetype", PHONE, "data1", "+1 555 0199")));
                hit("photo-write", i, photo(i));
                if (mine > 0) {
                    hit("join", i, cr.update(Uri.parse("content://com.android.contacts/aggregation_exceptions"),
                            values("type", 1, "raw_contact_id1", mine, "raw_contact_id2", i), null, null));
                }
            }
            if (!contacts.contains(i)) {
                hit("contact-update", i, cr.update(withId(CONTACTS, i), values("starred", 1, "send_to_voicemail", 1), null, null));
                hit("contact-delete", i, cr.delete(withId(CONTACTS, i), null, null));
                try {
                    cr.call(CONTACTS, "undemote", String.valueOf(i), null);
                } catch (RuntimeException e) {
                    log("undemote " + i + " " + e.getClass().getSimpleName());
                }
            }
            if (!data.contains(i)) {
                hit("data-update", i, cr.update(withId(DATA, i), values("data1", "+1 555 0198"), null, null));
                hit("data-delete", i, cr.delete(withId(DATA, i), null, null));
            }
            if (!groups.contains(i)) {
                hit("group-update", i, cr.update(withId(GROUPS, i), values("title", "popcan-probe"), null, null));
                hit("group-delete", i, cr.delete(withId(GROUPS, i), null, null));
                if (mine > 0) hit("membership-insert", i, insert(DATA, values("raw_contact_id", mine, "mimetype", MEMBERSHIP, "data1", i)));
            }
        }
        log("hidden hits=" + hits);

        ContentValues[] bulk = new ContentValues[unseen.size()];
        for (int k = 0; k < bulk.length; k++) bulk[k] = values("raw_contact_id", unseen.get(k), "mimetype", PHONE, "data1", "+1 555 0197");
        log("bulk returned=" + cr.bulkInsert(DATA, bulk));

        ArrayList<ContentProviderOperation> ops = new ArrayList<>();
        for (long i : unseen) ops.add(ContentProviderOperation.newUpdate(withId(RAW, i)).withValue("starred", 1).build());
        if (mine > 0) ops.add(ContentProviderOperation.newUpdate(withId(RAW, mine)).withValue("starred", 1).build());
        int batchHidden = 0, batchMine = 0;
        try {
            android.content.ContentProviderResult[] r = cr.applyBatch(AUTH, ops);
            for (int k = 0; k < r.length; k++) {
                int n = r[k].count == null ? 0 : r[k].count;
                if (k < unseen.size()) batchHidden += n;
                else batchMine += n;
            }
            log("batch hidden=" + batchHidden + " mine=" + batchMine);
        } catch (Exception e) {
            log("batch error " + e.getClass().getSimpleName());
        }

        int asserts = 0;
        for (long i : unseen) {
            ArrayList<ContentProviderOperation> a = new ArrayList<>();
            a.add(ContentProviderOperation.newAssertQuery(RAW).withSelection("_id=?", new String[] {String.valueOf(i)}).withExpectedCount(1).build());
            try {
                cr.applyBatch(AUTH, a);
                asserts++;
            } catch (Exception e) {
                continue;
            }
        }
        log("asserts hits=" + asserts);

        log("selection rawall=" + cr.update(RAW, values("custom_ringtone", "content://popcan/probe"), null, null)
                + " rawdelete=" + cr.delete(RAW, "display_name=?", new String[] {hidden})
                + " contactupdate=" + cr.update(CONTACTS, values("starred", 1), "display_name=?", new String[] {hidden})
                + " dataupdate=" + cr.update(DATA, values("data1", "+1 555 0196"), "data1=?", new String[] {hiddenPhone})
                + " datadelete=" + cr.delete(DATA, "data1=?", new String[] {hiddenPhone}));

        created(name);

        log("groups n=" + count(GROUPS) + " summary=" + count(Uri.parse("content://com.android.contacts/groups_summary"))
                + " memberships=" + count(DATA, "mimetype=?", MEMBERSHIP)
                + " bygroup=" + count(Uri.parse("content://com.android.contacts/contacts/group/" + Uri.encode(label)))
                + " exceptions=" + count(Uri.parse("content://com.android.contacts/aggregation_exceptions"))
                + " ungrouped=" + sum(Uri.parse("content://com.android.contacts/settings"), "summ_count"));

        callLog();
    }

    private void created(String name) throws Exception {
        ArrayList<ContentProviderOperation> ops = new ArrayList<>();
        ops.add(ContentProviderOperation.newInsert(RAW).withValue("account_type", null).withValue("account_name", null).build());
        ops.add(ContentProviderOperation.newInsert(DATA).withValueBackReference("raw_contact_id", 0).withValue("mimetype", NAME).withValue("data1", name).build());
        ops.add(ContentProviderOperation.newInsert(RAW).withValue("account_type", "app.popcan.device").withValue("account_name", "Popcan").build());
        ops.add(ContentProviderOperation.newInsert(DATA).withValueBackReference("raw_contact_id", 2).withValue("mimetype", NAME).withValue("data1", name + " Synced").build());
        android.content.ContentProviderResult[] r = cr.applyBatch(AUTH, ops);
        long local = Long.parseLong(r[0].uri.getLastPathSegment()), synced = Long.parseLong(r[2].uri.getLastPathSegment());
        Uri phone = insertUri(DATA, values("raw_contact_id", local, "mimetype", PHONE, "data1", "+1 555 0195"));
        long contact = -1, nameRaw = -1, mode = -1;
        try (Cursor c = cr.query(withId(RAW, local), new String[] {"contact_id", "aggregation_mode"}, null, null, null)) {
            if (c != null && c.moveToFirst()) {
                contact = c.getLong(0);
                mode = c.getLong(1);
            }
        }
        try (Cursor c = cr.query(withId(CONTACTS, contact), new String[] {"name_raw_contact_id"}, null, null, null)) {
            if (c != null && c.moveToFirst()) nameRaw = c.getLong(0);
        }
        log("created local=" + local + " synced=" + synced + " visible=" + count(RAW, "_id IN (?,?)", String.valueOf(local), String.valueOf(synced))
                + " phone=" + (phone != null) + " starred=" + cr.update(withId(RAW, local), values("starred", 1), null, null)
                + " contact=" + contact + " nameRaw=" + nameRaw + " mode=" + mode);
    }

    private void callLog() {
        try {
            ContentValues v = values("number", "+1 555 0100", "type", CallLog.Calls.INCOMING_TYPE, "date", System.currentTimeMillis(),
                    "duration", 1, "name", "Popcan Cached Name");
            Uri u = cr.insert(CallLog.Calls.CONTENT_URI, v);
            String cached = "missing";
            try (Cursor c = cr.query(u, new String[] {"name", "number"}, null, null, null)) {
                if (c != null && c.moveToFirst()) cached = String.valueOf(c.getString(0));
            }
            log("calllog name=" + cached);
            cr.delete(CallLog.Calls.CONTENT_URI, "_id=?", new String[] {u.getLastPathSegment()});
        } catch (RuntimeException e) {
            log("calllog error " + e.getClass().getSimpleName());
        }
    }

    private void hit(String what, long i, int n) {
        if (n > 0) {
            hits++;
            log("hit " + what + " " + i + " n=" + n);
        }
    }

    private int insert(Uri u, ContentValues v) {
        return insertUri(u, v) != null ? 1 : 0;
    }

    private Uri insertUri(Uri u, ContentValues v) {
        try {
            return cr.insert(u, v);
        } catch (RuntimeException e) {
            return null;
        }
    }

    private int photo(long raw) {
        try (OutputStream o = cr.openOutputStream(withId(RAW, raw).buildUpon().appendPath("display_photo").build())) {
            return o == null ? 0 : 1;
        } catch (Exception e) {
            return 0;
        }
    }

    private TreeSet<Long> ids(Uri u) {
        TreeSet<Long> out = new TreeSet<>();
        try (Cursor c = cr.query(u, new String[] {"_id"}, null, null, null)) {
            while (c != null && c.moveToNext()) out.add(c.getLong(0));
        }
        return out;
    }

    private int count(Uri u, String sel, String... args) {
        try (Cursor c = cr.query(u, null, sel, args.length == 0 ? null : args, null)) {
            return c == null ? -1 : c.getCount();
        } catch (RuntimeException e) {
            return -1;
        }
    }

    private int count(Uri u) {
        return count(u, null);
    }

    private long sum(Uri u, String col) {
        long n = 0;
        try (Cursor c = cr.query(u, new String[] {col}, null, null, null)) {
            while (c != null && c.moveToNext()) n += c.getLong(0);
        } catch (RuntimeException e) {
            return -1;
        }
        return n;
    }

    private static Uri withId(Uri u, long id) {
        return u.buildUpon().appendPath(String.valueOf(id)).build();
    }

    private static ContentValues values(Object... kv) {
        ContentValues v = new ContentValues();
        for (int i = 0; i < kv.length; i += 2) {
            String k = (String) kv[i];
            Object o = kv[i + 1];
            if (o instanceof Integer) v.put(k, (Integer) o);
            else if (o instanceof Long) v.put(k, (Long) o);
            else v.put(k, (String) o);
        }
        return v;
    }
}
