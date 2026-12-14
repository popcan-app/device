package app.popcan.device;

import android.content.ContentProviderOperation;
import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.net.Uri;
import android.provider.ContactsContract;
import android.provider.ContactsContract.CommonDataKinds.Email;
import android.provider.ContactsContract.CommonDataKinds.GroupMembership;
import android.provider.ContactsContract.CommonDataKinds.Note;
import android.provider.ContactsContract.CommonDataKinds.Organization;
import android.provider.ContactsContract.CommonDataKinds.Phone;
import android.provider.ContactsContract.CommonDataKinds.Photo;
import android.provider.ContactsContract.CommonDataKinds.StructuredName;
import android.provider.ContactsContract.CommonDataKinds.StructuredPostal;
import android.provider.ContactsContract.Data;
import android.provider.ContactsContract.Groups;
import android.provider.ContactsContract.RawContacts;
import android.util.Base64;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.Map;
import org.json.JSONArray;
import org.json.JSONObject;

final class ContactsSync {
    private final ContentResolver cr;
    private final Context ctx;

    ContactsSync(Context c) {
        ctx = c;
        cr = c.getContentResolver();
    }

    private static Uri sync(Uri u) {
        return u.buildUpon()
                .appendQueryParameter(ContactsContract.CALLER_IS_SYNCADAPTER, "true")
                .appendQueryParameter(RawContacts.ACCOUNT_NAME, Accounts.NAME)
                .appendQueryParameter(RawContacts.ACCOUNT_TYPE, Accounts.TYPE)
                .build();
    }

    private static final String MINE = RawContacts.ACCOUNT_TYPE + "=? AND " + RawContacts.ACCOUNT_NAME + "=?";
    private static final String[] MINE_ARGS = {Accounts.TYPE, Accounts.NAME};
    private boolean visibleEnsured;

    synchronized void ensureVisibleOnce() {
        if (visibleEnsured) return;
        ensureVisible();
        visibleEnsured = true;
    }

    void ensureVisible() {
        ContentValues v = new ContentValues();
        v.put(ContactsContract.Settings.ACCOUNT_NAME, Accounts.NAME);
        v.put(ContactsContract.Settings.ACCOUNT_TYPE, Accounts.TYPE);
        v.put(ContactsContract.Settings.UNGROUPED_VISIBLE, 1);
        v.put(ContactsContract.Settings.SHOULD_SYNC, 0);
        cr.insert(sync(ContactsContract.Settings.CONTENT_URI), v);
    }

    JSONObject push(JSONObject p) throws Exception {
        ensureVisibleOnce();
        JSONArray in = Limits.items(p, "contacts");
        JSONArray out = new JSONArray();
        int upserted = 0, deleted = 0;
        for (int i = 0; i < in.length(); i++) {
            JSONObject c = in.getJSONObject(i);
            String id = Limits.id(c, "id");
            Long raw = rawBySource(id);
            if (c.optBoolean("deleted")) {
                if (raw != null) {
                    cr.delete(sync(RawContacts.CONTENT_URI), RawContacts._ID + "=?", new String[] {String.valueOf(raw)});
                    deleted++;
                }
                out.put(new JSONObject().put("id", id).put("deleted", true));
                continue;
            }
            ArrayList<ContentProviderOperation> ops = new ArrayList<>();
            ContentValues rv = new ContentValues();
            rv.put(RawContacts.SOURCE_ID, id);
            rv.put(RawContacts.SYNC1, c.optString("version", ""));
            rv.put(RawContacts.STARRED, c.optBoolean("starred") ? 1 : 0);
            rv.put(RawContacts.DIRTY, 0);
            int back = -1;
            if (raw == null) {
                rv.put(RawContacts.ACCOUNT_NAME, Accounts.NAME);
                rv.put(RawContacts.ACCOUNT_TYPE, Accounts.TYPE);
                ops.add(ContentProviderOperation.newInsert(sync(RawContacts.CONTENT_URI)).withValues(rv).build());
                back = 0;
            } else {
                ops.add(ContentProviderOperation.newUpdate(sync(RawContacts.CONTENT_URI))
                        .withSelection(RawContacts._ID + "=?", new String[] {String.valueOf(raw)}).withValues(rv).build());
                ops.add(ContentProviderOperation.newDelete(sync(Data.CONTENT_URI))
                        .withSelection(Data.RAW_CONTACT_ID + "=?", new String[] {String.valueOf(raw)}).build());
            }
            ArrayList<ContentValues> rows = dataRows(c);
            for (String label : groups(c)) {
                ContentValues gv = row(GroupMembership.CONTENT_ITEM_TYPE);
                gv.put(GroupMembership.GROUP_ROW_ID, group(label));
                rows.add(gv);
            }
            for (ContentValues dv : rows) {
                ContentProviderOperation.Builder b = ContentProviderOperation.newInsert(sync(Data.CONTENT_URI)).withValues(dv);
                if (back >= 0) b.withValueBackReference(Data.RAW_CONTACT_ID, back);
                else b.withValue(Data.RAW_CONTACT_ID, raw);
                ops.add(b.build());
            }
            android.content.ContentProviderResult[] r = cr.applyBatch(ContactsContract.AUTHORITY, ops);
            long localId = raw != null ? raw : Long.parseLong(r[0].uri.getLastPathSegment());
            upserted++;
            out.put(new JSONObject().put("id", id).put("localId", localId));
        }
        return new JSONObject().put("upserted", upserted).put("deleted", deleted).put("items", out);
    }

    static ArrayList<String> groups(JSONObject c) throws Exception {
        JSONArray a = Limits.list(c, "groups");
        ArrayList<String> out = new ArrayList<>();
        for (int i = 0; i < a.length(); i++) {
            String g = a.opt(i) instanceof String ? a.getString(i) : "";
            if (g.isEmpty() || g.length() > Limits.ID || g.indexOf('\0') >= 0) throw new Server.Failure("bad_params", "groups must be 1 to " + Limits.ID + " characters");
            if (!out.contains(g)) out.add(g);
        }
        return out;
    }

    private long group(String label) {
        try (Cursor c = cr.query(sync(Groups.CONTENT_URI), new String[] {Groups._ID},
                MINE + " AND " + Groups.SOURCE_ID + "=? AND " + Groups.DELETED + "=0", new String[] {Accounts.TYPE, Accounts.NAME, label}, null)) {
            if (c != null && c.moveToFirst()) return c.getLong(0);
        }
        ContentValues v = new ContentValues();
        v.put(Groups.ACCOUNT_NAME, Accounts.NAME);
        v.put(Groups.ACCOUNT_TYPE, Accounts.TYPE);
        v.put(Groups.SOURCE_ID, label);
        v.put(Groups.TITLE, label);
        v.put(Groups.GROUP_VISIBLE, 1);
        return Long.parseLong(cr.insert(sync(Groups.CONTENT_URI), v).getLastPathSegment());
    }

    private Map<Long, String> labels() {
        Map<Long, String> m = new HashMap<>();
        try (Cursor c = cr.query(sync(Groups.CONTENT_URI), new String[] {Groups._ID, Groups.SOURCE_ID, Groups.TITLE},
                MINE + " AND " + Groups.DELETED + "=0", MINE_ARGS, null)) {
            while (c != null && c.moveToNext()) m.put(c.getLong(0), c.isNull(1) ? c.getString(2) : c.getString(1));
        }
        return m;
    }

    private Long rawBySource(String id) {
        try (Cursor c = cr.query(sync(RawContacts.CONTENT_URI), new String[] {RawContacts._ID},
                MINE + " AND " + RawContacts.SOURCE_ID + "=?", new String[] {Accounts.TYPE, Accounts.NAME, id}, null)) {
            return c != null && c.moveToFirst() ? c.getLong(0) : null;
        }
    }

    private static ArrayList<ContentValues> dataRows(JSONObject c) throws Exception {
        ArrayList<ContentValues> rows = new ArrayList<>();
        JSONObject n = c.optJSONObject("name");
        if (n != null) {
            ContentValues v = row(StructuredName.CONTENT_ITEM_TYPE);
            put(v, StructuredName.DISPLAY_NAME, n, "display");
            put(v, StructuredName.GIVEN_NAME, n, "given");
            put(v, StructuredName.FAMILY_NAME, n, "family");
            put(v, StructuredName.MIDDLE_NAME, n, "middle");
            put(v, StructuredName.PREFIX, n, "prefix");
            put(v, StructuredName.SUFFIX, n, "suffix");
            rows.add(v);
        }
        JSONArray phones = Limits.list(c, "phones");
        for (int i = 0; i < phones.length(); i++) {
            JSONObject o = phones.getJSONObject(i);
            ContentValues v = row(Phone.CONTENT_ITEM_TYPE);
            v.put(Phone.NUMBER, Limits.text(o, "number"));
            typed(v, Phone.TYPE, Phone.LABEL, o, Types.PHONE);
            rows.add(v);
        }
        JSONArray emails = Limits.list(c, "emails");
        for (int i = 0; i < emails.length(); i++) {
            JSONObject o = emails.getJSONObject(i);
            ContentValues v = row(Email.CONTENT_ITEM_TYPE);
            v.put(Email.ADDRESS, Limits.text(o, "address"));
            typed(v, Email.TYPE, Email.LABEL, o, Types.EMAIL);
            rows.add(v);
        }
        JSONArray addresses = Limits.list(c, "addresses");
        for (int i = 0; i < addresses.length(); i++) {
            JSONObject o = addresses.getJSONObject(i);
            ContentValues v = row(StructuredPostal.CONTENT_ITEM_TYPE);
            v.put(StructuredPostal.FORMATTED_ADDRESS, Limits.text(o, "formatted"));
            typed(v, StructuredPostal.TYPE, StructuredPostal.LABEL, o, Types.POSTAL);
            rows.add(v);
        }
        JSONObject org = c.optJSONObject("organization");
        if (org != null) {
            ContentValues v = row(Organization.CONTENT_ITEM_TYPE);
            put(v, Organization.COMPANY, org, "company");
            put(v, Organization.TITLE, org, "title");
            rows.add(v);
        }
        if (c.has("note")) {
            ContentValues v = row(Note.CONTENT_ITEM_TYPE);
            v.put(Note.NOTE, Limits.text(c, "note"));
            rows.add(v);
        }
        if (c.has("photo")) {
            byte[] photo = Base64.decode(c.getString("photo"), Base64.DEFAULT);
            if (photo.length > Limits.PHOTO_BYTES) throw new Server.Failure("bad_params", "photo too large");
            ContentValues v = row(Photo.CONTENT_ITEM_TYPE);
            v.put(Photo.PHOTO, photo);
            rows.add(v);
        }
        return rows;
    }

    private static ContentValues row(String mime) {
        ContentValues v = new ContentValues();
        v.put(Data.MIMETYPE, mime);
        return v;
    }

    private static void put(ContentValues v, String col, JSONObject o, String key) throws Server.Failure {
        if (o.has(key)) v.put(col, Limits.text(o, key));
    }

    private static void typed(ContentValues v, String typeCol, String labelCol, JSONObject o, Types t) throws Server.Failure {
        String type = o.optString("type", "other");
        if (o.has("label") || type.equals("custom")) {
            v.put(typeCol, 0);
            v.put(labelCol, Limits.text(o, "label"));
        } else {
            v.put(typeCol, t.code(type));
        }
    }

    JSONObject read(long raw) throws Exception {
        JSONObject c = new JSONObject();
        JSONArray phones = new JSONArray(), emails = new JSONArray(), addresses = new JSONArray(), groups = new JSONArray();
        Map<Long, String> labels = null;
        try (Cursor r = cr.query(sync(RawContacts.CONTENT_URI), new String[] {RawContacts.STARRED},
                RawContacts._ID + "=?", new String[] {String.valueOf(raw)}, null)) {
            if (r != null && r.moveToFirst()) c.put("starred", r.getInt(0) == 1);
        }
        try (Cursor d = cr.query(sync(Data.CONTENT_URI), null, Data.RAW_CONTACT_ID + "=?",
                new String[] {String.valueOf(raw)}, Data._ID)) {
            while (d != null && d.moveToNext()) {
                String mime = str(d, Data.MIMETYPE);
                switch (mime) {
                    case StructuredName.CONTENT_ITEM_TYPE:
                        JSONObject n = new JSONObject();
                        opt(n, "display", str(d, StructuredName.DISPLAY_NAME));
                        opt(n, "given", str(d, StructuredName.GIVEN_NAME));
                        opt(n, "family", str(d, StructuredName.FAMILY_NAME));
                        opt(n, "middle", str(d, StructuredName.MIDDLE_NAME));
                        opt(n, "prefix", str(d, StructuredName.PREFIX));
                        opt(n, "suffix", str(d, StructuredName.SUFFIX));
                        c.put("name", n);
                        break;
                    case Phone.CONTENT_ITEM_TYPE:
                        phones.put(typedOut(d, "number", Phone.NUMBER, Phone.TYPE, Phone.LABEL, Types.PHONE));
                        break;
                    case Email.CONTENT_ITEM_TYPE:
                        emails.put(typedOut(d, "address", Email.ADDRESS, Email.TYPE, Email.LABEL, Types.EMAIL));
                        break;
                    case StructuredPostal.CONTENT_ITEM_TYPE:
                        addresses.put(typedOut(d, "formatted", StructuredPostal.FORMATTED_ADDRESS, StructuredPostal.TYPE,
                                StructuredPostal.LABEL, Types.POSTAL));
                        break;
                    case Organization.CONTENT_ITEM_TYPE:
                        JSONObject org = new JSONObject();
                        opt(org, "company", str(d, Organization.COMPANY));
                        opt(org, "title", str(d, Organization.TITLE));
                        c.put("organization", org);
                        break;
                    case Note.CONTENT_ITEM_TYPE:
                        opt(c, "note", str(d, Note.NOTE));
                        break;
                    case GroupMembership.CONTENT_ITEM_TYPE:
                        if (labels == null) labels = labels();
                        String label = labels.get(d.getLong(d.getColumnIndexOrThrow(GroupMembership.GROUP_ROW_ID)));
                        if (label != null) groups.put(label);
                        break;
                    case Photo.CONTENT_ITEM_TYPE:
                        byte[] b = d.getBlob(d.getColumnIndexOrThrow(Photo.PHOTO));
                        if (b != null) c.put("photo", Base64.encodeToString(b, Base64.NO_WRAP));
                        break;
                    default:
                        break;
                }
            }
        }
        if (phones.length() > 0) c.put("phones", phones);
        if (emails.length() > 0) c.put("emails", emails);
        if (addresses.length() > 0) c.put("addresses", addresses);
        if (groups.length() > 0) c.put("groups", groups);
        return c;
    }

    private static JSONObject typedOut(Cursor d, String key, String col, String typeCol, String labelCol, Types t) throws Exception {
        JSONObject o = new JSONObject().put(key, str(d, col));
        int type = d.getInt(d.getColumnIndexOrThrow(typeCol));
        if (type == 0) {
            o.put("type", "custom");
            opt(o, "label", str(d, labelCol));
        } else {
            o.put("type", t.label(type));
        }
        return o;
    }

    private static String str(Cursor c, String col) {
        int i = c.getColumnIndex(col);
        return i < 0 || c.isNull(i) ? null : c.getString(i);
    }

    private static void opt(JSONObject o, String k, String v) throws Exception {
        if (v != null) o.put(k, v);
    }

    JSONObject pull(JSONObject p) throws Exception {
        int limit = Limits.limit(p);
        JSONArray changes = new JSONArray();
        boolean more = false;
        Map<Long, JSONArray> by = null;
        try (Cursor c = cr.query(sync(RawContacts.CONTENT_URI),
                new String[] {RawContacts._ID, RawContacts.SOURCE_ID, RawContacts.SYNC1, RawContacts.VERSION, RawContacts.DELETED},
                MINE + " AND (" + RawContacts.DIRTY + "=1 OR " + RawContacts.DELETED + "=1)", MINE_ARGS, RawContacts._ID)) {
            while (c != null && c.moveToNext()) {
                if (changes.length() == limit) {
                    more = true;
                    break;
                }
                long raw = c.getLong(0);
                JSONObject ch = new JSONObject().put("localId", raw).put("localVersion", c.getLong(3));
                if (!c.isNull(1)) ch.put("id", c.getString(1));
                if (!c.isNull(2) && !c.getString(2).isEmpty()) ch.put("version", c.getString(2));
                boolean deleted = c.getInt(4) == 1;
                ch.put("deleted", deleted);
                if (c.isNull(1)) {
                    if (by == null) by = ContactsVisibility.createdBy(ctx);
                    if (by.containsKey(raw)) ch.put("createdBy", by.get(raw));
                }
                if (!deleted) ch.put("contact", read(raw));
                changes.put(ch);
            }
        }
        return new JSONObject().put("changes", changes).put("more", more);
    }

    JSONObject ack(JSONObject p) throws Exception {
        JSONArray in = Limits.items(p, "items");
        JSONArray stale = new JSONArray();
        int done = 0;
        for (int i = 0; i < in.length(); i++) {
            JSONObject a = in.getJSONObject(i);
            long raw = a.getLong("localId");
            String[] args = {String.valueOf(raw), String.valueOf(a.getLong("localVersion")), Accounts.TYPE, Accounts.NAME};
            String where = RawContacts._ID + "=? AND " + RawContacts.VERSION + "=? AND " + MINE;
            int n;
            if (deletedRow(raw)) {
                n = cr.delete(sync(RawContacts.CONTENT_URI), where, args);
            } else {
                ContentValues v = new ContentValues();
                if (a.has("id")) v.put(RawContacts.SOURCE_ID, Limits.id(a, "id"));
                if (a.has("version")) v.put(RawContacts.SYNC1, a.getString("version"));
                v.put(RawContacts.DIRTY, 0);
                n = cr.update(sync(RawContacts.CONTENT_URI), v, where, args);
            }
            if (n == 1) done++;
            else stale.put(raw);
        }
        return new JSONObject().put("acked", done).put("stale", stale);
    }

    private boolean deletedRow(long raw) {
        try (Cursor c = cr.query(sync(RawContacts.CONTENT_URI), new String[] {RawContacts.DELETED},
                RawContacts._ID + "=?", new String[] {String.valueOf(raw)}, null)) {
            return c != null && c.moveToFirst() && c.getInt(0) == 1;
        }
    }

    JSONObject list(JSONObject p) throws Exception {
        int limit = Limits.limit(p);
        int offset = Math.max(0, p.optInt("offset", 0));
        JSONArray out = new JSONArray();
        int total = 0;
        try (Cursor c = cr.query(sync(RawContacts.CONTENT_URI), new String[] {RawContacts._ID, RawContacts.SOURCE_ID, RawContacts.SYNC1},
                MINE + " AND " + RawContacts.DELETED + "=0", MINE_ARGS, RawContacts._ID)) {
            if (c != null) {
                total = c.getCount();
                if (c.moveToPosition(offset)) {
                    do {
                        JSONObject o = new JSONObject().put("localId", c.getLong(0));
                        if (!c.isNull(1)) o.put("id", c.getString(1));
                        if (!c.isNull(2) && !c.getString(2).isEmpty()) o.put("version", c.getString(2));
                        o.put("contact", read(c.getLong(0)));
                        out.put(o);
                    } while (out.length() < limit && c.moveToNext());
                }
            }
        }
        return new JSONObject().put("contacts", out).put("total", total);
    }

    JSONObject reset(JSONObject p) throws Exception {
        int n = cr.delete(sync(RawContacts.CONTENT_URI), MINE, MINE_ARGS);
        cr.delete(sync(Groups.CONTENT_URI), MINE, MINE_ARGS);
        return new JSONObject().put("deleted", n);
    }

    int dirty() {
        try (Cursor c = cr.query(sync(RawContacts.CONTENT_URI), new String[] {RawContacts._ID},
                MINE + " AND (" + RawContacts.DIRTY + "=1 OR " + RawContacts.DELETED + "=1)", MINE_ARGS, null)) {
            return c == null ? 0 : c.getCount();
        }
    }
}
