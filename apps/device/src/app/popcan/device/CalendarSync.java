package app.popcan.device;

import android.content.ContentResolver;
import android.content.ContentUris;
import android.content.ContentValues;
import android.content.Context;
import android.database.Cursor;
import android.net.Uri;
import android.provider.CalendarContract;
import android.provider.CalendarContract.Calendars;
import android.provider.CalendarContract.Events;
import android.provider.CalendarContract.Reminders;
import java.security.MessageDigest;
import java.util.TimeZone;
import org.json.JSONArray;
import org.json.JSONObject;

final class CalendarSync {
    private final ContentResolver cr;

    CalendarSync(Context c) {
        cr = c.getContentResolver();
    }

    private static Uri sync(Uri u) {
        return u.buildUpon()
                .appendQueryParameter(CalendarContract.CALLER_IS_SYNCADAPTER, "true")
                .appendQueryParameter(Calendars.ACCOUNT_NAME, Accounts.NAME)
                .appendQueryParameter(Calendars.ACCOUNT_TYPE, Accounts.TYPE)
                .build();
    }

    private static final String MINE = Calendars.ACCOUNT_TYPE + "=? AND " + Calendars.ACCOUNT_NAME + "=?";
    private static final String[] MINE_ARGS = {Accounts.TYPE, Accounts.NAME};
    private static final String[] EVENT_COLS = {Events._ID, Events._SYNC_ID, Events.SYNC_DATA1, Events.DELETED, Events.CALENDAR_ID,
        Events.TITLE, Events.DESCRIPTION, Events.EVENT_LOCATION, Events.DTSTART, Events.DTEND, Events.DURATION, Events.ALL_DAY,
        Events.EVENT_TIMEZONE, Events.RRULE, Events.EXDATE, Events.AVAILABILITY, Events.STATUS};

    JSONObject pushCalendars(JSONObject p) throws Exception {
        JSONArray in = Limits.items(p, "calendars");
        JSONArray out = new JSONArray();
        for (int i = 0; i < in.length(); i++) {
            JSONObject c = in.getJSONObject(i);
            String id = Limits.id(c, "id");
            Long local = calendarBySource(id);
            if (c.optBoolean("deleted")) {
                if (local != null) cr.delete(sync(ContentUris.withAppendedId(Calendars.CONTENT_URI, local)), null, null);
                out.put(new JSONObject().put("id", id).put("deleted", true));
                continue;
            }
            ContentValues v = new ContentValues();
            String name = Limits.text(c, "name");
            v.put(Calendars._SYNC_ID, id);
            v.put(Calendars.NAME, name);
            v.put(Calendars.CALENDAR_DISPLAY_NAME, name);
            v.put(Calendars.CALENDAR_COLOR, color(c));
            v.put(Calendars.CALENDAR_TIME_ZONE, zone(c, "timezone", TimeZone.getDefault().getID()));
            v.put(Calendars.VISIBLE, c.optBoolean("visible", true) ? 1 : 0);
            v.put(Calendars.CALENDAR_ACCESS_LEVEL, c.optBoolean("readOnly") ? Calendars.CAL_ACCESS_READ : Calendars.CAL_ACCESS_OWNER);
            if (local == null) {
                v.put(Calendars.ACCOUNT_NAME, Accounts.NAME);
                v.put(Calendars.ACCOUNT_TYPE, Accounts.TYPE);
                v.put(Calendars.OWNER_ACCOUNT, Accounts.NAME);
                v.put(Calendars.SYNC_EVENTS, 1);
                local = ContentUris.parseId(cr.insert(sync(Calendars.CONTENT_URI), v));
            } else {
                cr.update(sync(ContentUris.withAppendedId(Calendars.CONTENT_URI, local)), v, null, null);
            }
            out.put(new JSONObject().put("id", id).put("localId", local));
        }
        return new JSONObject().put("items", out);
    }

    JSONObject calendars(JSONObject p) throws Exception {
        JSONArray out = new JSONArray();
        try (Cursor c = cr.query(sync(Calendars.CONTENT_URI), new String[] {Calendars._ID, Calendars._SYNC_ID, Calendars.NAME,
                Calendars.CALENDAR_COLOR, Calendars.CALENDAR_TIME_ZONE, Calendars.VISIBLE, Calendars.CALENDAR_ACCESS_LEVEL}, MINE, MINE_ARGS,
                Calendars._ID)) {
            while (c != null && c.moveToNext()) {
                JSONObject o = new JSONObject().put("localId", c.getLong(0));
                if (!c.isNull(1)) o.put("id", c.getString(1));
                o.put("name", c.getString(2)).put("color", String.format("#%06X", c.getInt(3) & 0xFFFFFF));
                if (!c.isNull(4)) o.put("timezone", c.getString(4));
                o.put("visible", c.getInt(5) == 1).put("readOnly", c.getInt(6) < Calendars.CAL_ACCESS_CONTRIBUTOR);
                out.put(o);
            }
        }
        return new JSONObject().put("calendars", out);
    }

    JSONObject push(JSONObject p) throws Exception {
        JSONArray in = Limits.items(p, "events");
        JSONArray out = new JSONArray();
        int upserted = 0, deleted = 0;
        for (int i = 0; i < in.length(); i++) {
            JSONObject e = in.getJSONObject(i);
            String id = Limits.id(e, "id");
            Long local = eventBySource(id);
            if (e.optBoolean("deleted")) {
                if (local != null) {
                    cr.delete(sync(ContentUris.withAppendedId(Events.CONTENT_URI, local)), null, null);
                    deleted++;
                }
                out.put(new JSONObject().put("id", id).put("deleted", true));
                continue;
            }
            Long cal = calendarBySource(Limits.id(e, "calendar"));
            if (cal == null) throw new Server.Failure("not_found", "no calendar " + e.optString("calendar") + " for event " + id);
            ContentValues v = eventValues(e);
            v.put(Events.CALENDAR_ID, cal);
            v.put(Events._SYNC_ID, id);
            v.put(Events.SYNC_DATA1, e.optString("version", ""));
            v.put(Events.DIRTY, 0);
            if (local == null) {
                local = ContentUris.parseId(cr.insert(sync(Events.CONTENT_URI), v));
            } else {
                cr.update(sync(ContentUris.withAppendedId(Events.CONTENT_URI, local)), v, null, null);
                cr.delete(sync(Reminders.CONTENT_URI), Reminders.EVENT_ID + "=?", new String[] {String.valueOf(local)});
            }
            JSONArray rem = Limits.list(e, "reminders");
            for (int k = 0; k < rem.length(); k++) {
                ContentValues r = new ContentValues();
                r.put(Reminders.EVENT_ID, local);
                r.put(Reminders.MINUTES, rem.getInt(k));
                r.put(Reminders.METHOD, Reminders.METHOD_ALERT);
                cr.insert(sync(Reminders.CONTENT_URI), r);
            }
            upserted++;
            out.put(new JSONObject().put("id", id).put("localId", local));
        }
        return new JSONObject().put("upserted", upserted).put("deleted", deleted).put("items", out);
    }

    private static ContentValues eventValues(JSONObject e) throws Exception {
        ContentValues v = new ContentValues();
        v.put(Events.TITLE, e.has("title") ? Limits.text(e, "title") : "");
        v.put(Events.DESCRIPTION, e.has("description") ? Limits.text(e, "description") : null);
        v.put(Events.EVENT_LOCATION, e.has("location") ? Limits.text(e, "location") : null);
        boolean allDay = e.optBoolean("allDay");
        if (!e.has("start")) throw new Server.Failure("bad_params", "start is required");
        v.put(Events.DTSTART, e.getLong("start"));
        v.put(Events.ALL_DAY, allDay ? 1 : 0);
        v.put(Events.EVENT_TIMEZONE, allDay ? "UTC" : zone(e, "timezone", "UTC"));
        String rrule = e.has("rrule") ? Limits.text(e, "rrule") : null;
        v.put(Events.RRULE, rrule);
        v.put(Events.EXDATE, e.has("exdate") ? Limits.text(e, "exdate") : null);
        if (rrule != null) {
            if (!e.has("duration")) throw new Server.Failure("bad_params", "a recurring event needs duration");
            v.put(Events.DURATION, Limits.text(e, "duration"));
            v.putNull(Events.DTEND);
        } else {
            if (!e.has("end")) throw new Server.Failure("bad_params", "end is required");
            v.put(Events.DTEND, e.getLong("end"));
            v.putNull(Events.DURATION);
        }
        v.put(Events.AVAILABILITY, e.optBoolean("free") ? Events.AVAILABILITY_FREE : Events.AVAILABILITY_BUSY);
        String status = e.optString("status", "confirmed");
        switch (status) {
            case "tentative":
                v.put(Events.STATUS, Events.STATUS_TENTATIVE);
                break;
            case "cancelled":
                v.put(Events.STATUS, Events.STATUS_CANCELED);
                break;
            case "confirmed":
                v.put(Events.STATUS, Events.STATUS_CONFIRMED);
                break;
            default:
                throw new Server.Failure("bad_params", "unknown status " + status);
        }
        v.put(Events.HAS_ALARM, Limits.list(e, "reminders").length() > 0 ? 1 : 0);
        return v;
    }

    private static int color(JSONObject c) throws Server.Failure {
        String s = c.optString("color", "#3F7DE8");
        if (!s.matches("#[0-9A-Fa-f]{6}")) throw new Server.Failure("bad_params", "color must be #RRGGBB");
        return 0xFF000000 | Integer.parseInt(s.substring(1), 16);
    }

    private static String zone(JSONObject o, String key, String def) throws Server.Failure {
        if (!o.has(key)) return def;
        String z = Limits.text(o, key);
        if (!java.util.Arrays.asList(TimeZone.getAvailableIDs()).contains(z)) throw new Server.Failure("bad_params", "unknown time zone " + z);
        return z;
    }

    private Long calendarBySource(String id) {
        try (Cursor c = cr.query(sync(Calendars.CONTENT_URI), new String[] {Calendars._ID}, MINE + " AND " + Calendars._SYNC_ID + "=?",
                new String[] {Accounts.TYPE, Accounts.NAME, id}, null)) {
            return c != null && c.moveToFirst() ? c.getLong(0) : null;
        }
    }

    private String calendarSource(long local) {
        try (Cursor c = cr.query(sync(Calendars.CONTENT_URI), new String[] {Calendars._SYNC_ID}, Calendars._ID + "=?",
                new String[] {String.valueOf(local)}, null)) {
            return c != null && c.moveToFirst() ? c.getString(0) : null;
        }
    }

    private static final String MINE_EVENTS = Events.ACCOUNT_TYPE + "=? AND " + Events.ACCOUNT_NAME + "=?";

    private Long eventBySource(String id) {
        try (Cursor c = cr.query(sync(Events.CONTENT_URI), new String[] {Events._ID}, MINE_EVENTS + " AND " + Events._SYNC_ID + "=?",
                new String[] {Accounts.TYPE, Accounts.NAME, id}, null)) {
            return c != null && c.moveToFirst() ? c.getLong(0) : null;
        }
    }

    private JSONObject read(Cursor c) throws Exception {
        JSONObject e = new JSONObject();
        String cal = calendarSource(c.getLong(4));
        if (cal != null) e.put("calendar", cal);
        e.put("localCalendarId", c.getLong(4));
        opt(e, "title", c, 5);
        opt(e, "description", c, 6);
        opt(e, "location", c, 7);
        e.put("start", c.getLong(8));
        if (!c.isNull(9)) e.put("end", c.getLong(9));
        opt(e, "duration", c, 10);
        e.put("allDay", c.getInt(11) == 1);
        opt(e, "timezone", c, 12);
        opt(e, "rrule", c, 13);
        opt(e, "exdate", c, 14);
        e.put("free", !c.isNull(15) && c.getInt(15) == Events.AVAILABILITY_FREE);
        int st = c.isNull(16) ? Events.STATUS_CONFIRMED : c.getInt(16);
        e.put("status", st == Events.STATUS_TENTATIVE ? "tentative" : st == Events.STATUS_CANCELED ? "cancelled" : "confirmed");
        JSONArray rem = new JSONArray();
        try (Cursor r = cr.query(sync(Reminders.CONTENT_URI), new String[] {Reminders.MINUTES}, Reminders.EVENT_ID + "=?",
                new String[] {String.valueOf(c.getLong(0))}, Reminders.MINUTES)) {
            while (r != null && r.moveToNext()) rem.put(r.getInt(0));
        }
        if (rem.length() > 0) e.put("reminders", rem);
        return e;
    }

    private static void opt(JSONObject o, String k, Cursor c, int i) throws Exception {
        if (!c.isNull(i)) o.put(k, c.getString(i));
    }

    private static String digest(String s) throws Exception {
        byte[] h = MessageDigest.getInstance("SHA-256").digest(s.getBytes(java.nio.charset.StandardCharsets.UTF_8));
        StringBuilder b = new StringBuilder();
        for (int i = 0; i < 12; i++) b.append(String.format("%02x", h[i]));
        return b.toString();
    }

    private JSONObject change(Cursor c) throws Exception {
        boolean deleted = c.getInt(3) == 1;
        JSONObject ch = new JSONObject().put("localId", c.getLong(0));
        if (!c.isNull(1)) ch.put("id", c.getString(1));
        if (!c.isNull(2) && !c.getString(2).isEmpty()) ch.put("version", c.getString(2));
        ch.put("deleted", deleted);
        String body = deleted ? "deleted" : read(c).toString();
        if (!deleted) ch.put("event", new JSONObject(body));
        ch.put("localVersion", digest(body));
        return ch;
    }

    private Cursor dirtyRows(String extra, String[] extraArgs) {
        String where = MINE_EVENTS + " AND (" + Events.DIRTY + "=1 OR " + Events.DELETED + "=1)" + (extra == null ? "" : " AND " + extra);
        String[] args = extraArgs == null ? MINE_ARGS : new String[] {Accounts.TYPE, Accounts.NAME, extraArgs[0]};
        return cr.query(sync(Events.CONTENT_URI), EVENT_COLS, where, args, Events._ID);
    }

    JSONObject pull(JSONObject p) throws Exception {
        int limit = Limits.limit(p);
        JSONArray changes = new JSONArray();
        boolean more = false;
        try (Cursor c = dirtyRows(null, null)) {
            while (c != null && c.moveToNext()) {
                if (changes.length() == limit) {
                    more = true;
                    break;
                }
                changes.put(change(c));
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
            long local = a.getLong("localId");
            boolean ok = false;
            try (Cursor c = dirtyRows(Events._ID + "=?", new String[] {String.valueOf(local)})) {
                if (c != null && c.moveToFirst() && change(c).getString("localVersion").equals(a.optString("localVersion"))) {
                    Uri u = sync(ContentUris.withAppendedId(Events.CONTENT_URI, local));
                    if (c.getInt(3) == 1) {
                        ok = cr.delete(u, null, null) == 1;
                    } else {
                        ContentValues v = new ContentValues();
                        if (a.has("id")) v.put(Events._SYNC_ID, Limits.id(a, "id"));
                        if (a.has("version")) v.put(Events.SYNC_DATA1, a.getString("version"));
                        v.put(Events.DIRTY, 0);
                        ok = cr.update(u, v, null, null) == 1;
                    }
                }
            }
            if (ok) done++;
            else stale.put(local);
        }
        return new JSONObject().put("acked", done).put("stale", stale);
    }

    JSONObject list(JSONObject p) throws Exception {
        int limit = Limits.limit(p);
        int offset = Math.max(0, p.optInt("offset", 0));
        JSONArray out = new JSONArray();
        int total = 0;
        try (Cursor c = cr.query(sync(Events.CONTENT_URI), EVENT_COLS, MINE_EVENTS + " AND " + Events.DELETED + "=0", MINE_ARGS,
                Events._ID)) {
            if (c != null) {
                total = c.getCount();
                if (c.moveToPosition(offset)) {
                    do {
                        JSONObject o = new JSONObject().put("localId", c.getLong(0));
                        if (!c.isNull(1)) o.put("id", c.getString(1));
                        if (!c.isNull(2) && !c.getString(2).isEmpty()) o.put("version", c.getString(2));
                        o.put("event", read(c));
                        out.put(o);
                    } while (out.length() < limit && c.moveToNext());
                }
            }
        }
        return new JSONObject().put("events", out).put("total", total);
    }

    JSONObject reset(JSONObject p) throws Exception {
        return new JSONObject().put("deleted", cr.delete(sync(Calendars.CONTENT_URI), MINE, MINE_ARGS));
    }

    int dirty() {
        try (Cursor c = dirtyRows(null, null)) {
            return c == null ? 0 : c.getCount();
        }
    }
}
