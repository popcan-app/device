package app.popcan.device;

import android.content.ContentResolver;
import android.content.ContentUris;
import android.content.ContentValues;
import android.content.Context;
import android.content.Intent;
import android.database.Cursor;
import android.net.Uri;
import android.provider.CalendarContract;
import android.provider.CalendarContract.Calendars;
import android.provider.CalendarContract.Events;
import android.provider.CalendarContract.Reminders;
import java.security.MessageDigest;
import java.util.List;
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
        Events.EVENT_TIMEZONE, Events.RRULE, Events.EXDATE, Events.AVAILABILITY, Events.STATUS, Events.SYNC_DATA2, Events.SYNC_DATA3,
        Events.RDATE, Events.ORIGINAL_ID, Events.ORIGINAL_INSTANCE_TIME};

    static Uri handleIntent(Context ctx, Intent in, String callerPkg, int callerUser) {
        if (in == null) return null;
        ContentResolver cr = ctx.getContentResolver();
        Accounts.ensure(ctx);
        Long existingId = parseEventId(cr, in.getData());
        ContentValues v = new ContentValues();
        if (in.hasExtra(Events.TITLE)) v.put(Events.TITLE, nonNull(in.getStringExtra(Events.TITLE)));
        else if (existingId == null) v.put(Events.TITLE, "");
        if (in.hasExtra(Events.DESCRIPTION)) v.put(Events.DESCRIPTION, in.getStringExtra(Events.DESCRIPTION));
        if (in.hasExtra(Events.EVENT_LOCATION)) v.put(Events.EVENT_LOCATION, in.getStringExtra(Events.EVENT_LOCATION));
        boolean allDay = boolExtra(in, CalendarContract.EXTRA_EVENT_ALL_DAY, boolExtra(in, Events.ALL_DAY, false));
        boolean hasAllDay = in.hasExtra(CalendarContract.EXTRA_EVENT_ALL_DAY) || in.hasExtra(Events.ALL_DAY);
        if (hasAllDay || existingId == null) v.put(Events.ALL_DAY, allDay ? 1 : 0);
        long start = longExtra(in, CalendarContract.EXTRA_EVENT_BEGIN_TIME, longExtra(in, Events.DTSTART, Long.MIN_VALUE));
        boolean hasStart = start != Long.MIN_VALUE;
        if (!hasStart && existingId == null) start = System.currentTimeMillis();
        if (hasStart || existingId == null) v.put(Events.DTSTART, start);
        String rrule = in.getStringExtra(Events.RRULE);
        if (in.hasExtra(Events.RRULE)) v.put(Events.RRULE, rrule);
        if (rrule != null && !rrule.isEmpty()) {
            String dur = in.getStringExtra(Events.DURATION);
            v.put(Events.DURATION, dur != null && !dur.isEmpty() ? dur : "PT1H");
            v.putNull(Events.DTEND);
        } else {
            long end = longExtra(in, CalendarContract.EXTRA_EVENT_END_TIME, longExtra(in, Events.DTEND, Long.MIN_VALUE));
            if (end != Long.MIN_VALUE) {
                v.put(Events.DTEND, end);
                v.putNull(Events.DURATION);
            } else if (existingId == null) {
                v.put(Events.DTEND, start + (allDay ? 86_400_000L : 3_600_000L));
                v.putNull(Events.DURATION);
            }
        }
        String tz = in.getStringExtra(Events.EVENT_TIMEZONE);
        if (tz != null && !tz.isEmpty()) v.put(Events.EVENT_TIMEZONE, tz);
        else if (existingId == null) v.put(Events.EVENT_TIMEZONE, allDay ? "UTC" : TimeZone.getDefault().getID());
        if (in.hasExtra(Events.AVAILABILITY)) v.put(Events.AVAILABILITY, in.getIntExtra(Events.AVAILABILITY, Events.AVAILABILITY_BUSY));
        else if (existingId == null) v.put(Events.AVAILABILITY, Events.AVAILABILITY_BUSY);
        if (existingId == null) {
            v.put(Events.CALENDAR_ID, ensureDefaultCalendar(cr));
            v.put(Events.STATUS, Events.STATUS_CONFIRMED);
        }
        v.put(Events.DIRTY, 1);
        if (callerPkg != null && !callerPkg.isEmpty()) {
            v.put(Events.SYNC_DATA2, callerPkg);
            v.put(Events.SYNC_DATA3, Integer.toString(Math.max(0, callerUser)));
        }
        if (existingId != null) {
            Uri target = ContentUris.withAppendedId(Events.CONTENT_URI, existingId);
            if (cr.update(sync(target), v, null, null) > 0) return target;
            return null;
        }
        Uri inserted = cr.insert(sync(Events.CONTENT_URI), v);
        if (inserted == null) return null;
        return ContentUris.withAppendedId(Events.CONTENT_URI, ContentUris.parseId(inserted));
    }

    private static Long parseEventId(ContentResolver cr, Uri data) {
        if (data == null || !"com.android.calendar".equals(data.getAuthority())) return null;
        List<String> segs = data.getPathSegments();
        if (segs.size() < 2 || !"events".equals(segs.get(0))) return null;
        try {
            long id = Long.parseLong(segs.get(1));
            try (Cursor c = cr.query(sync(Events.CONTENT_URI), new String[] {Events._ID},
                    MINE_EVENTS + " AND " + Events._ID + "=?", new String[] {Accounts.TYPE, Accounts.NAME, String.valueOf(id)}, null)) {
                return c != null && c.moveToFirst() ? id : null;
            }
        } catch (NumberFormatException e) {
            return null;
        }
    }

    private static long ensureDefaultCalendar(ContentResolver cr) {
        try (Cursor c = cr.query(sync(Calendars.CONTENT_URI), new String[] {Calendars._ID},
                MINE + " AND " + Calendars.CALENDAR_ACCESS_LEVEL + ">=" + Calendars.CAL_ACCESS_CONTRIBUTOR, MINE_ARGS, Calendars._ID)) {
            if (c != null && c.moveToFirst()) return c.getLong(0);
        }
        ContentValues v = new ContentValues();
        v.put(Calendars.ACCOUNT_NAME, Accounts.NAME);
        v.put(Calendars.ACCOUNT_TYPE, Accounts.TYPE);
        v.put(Calendars.OWNER_ACCOUNT, Accounts.NAME);
        v.put(Calendars._SYNC_ID, "default");
        v.put(Calendars.NAME, "Popcan");
        v.put(Calendars.CALENDAR_DISPLAY_NAME, "Popcan");
        v.put(Calendars.CALENDAR_COLOR, 0xFF3F7DE8);
        v.put(Calendars.CALENDAR_TIME_ZONE, TimeZone.getDefault().getID());
        v.put(Calendars.VISIBLE, 1);
        v.put(Calendars.SYNC_EVENTS, 1);
        v.put(Calendars.CALENDAR_ACCESS_LEVEL, Calendars.CAL_ACCESS_OWNER);
        return ContentUris.parseId(cr.insert(sync(Calendars.CONTENT_URI), v));
    }

    private static boolean boolExtra(Intent in, String key, boolean def) {
        if (!in.hasExtra(key)) return def;
        Object o = in.getExtras() != null ? in.getExtras().get(key) : null;
        if (o instanceof Boolean) return (Boolean) o;
        if (o instanceof Number) return ((Number) o).intValue() != 0;
        return def;
    }

    private static long longExtra(Intent in, String key, long def) {
        if (!in.hasExtra(key)) return def;
        Object o = in.getExtras() != null ? in.getExtras().get(key) : null;
        return o instanceof Number ? ((Number) o).longValue() : def;
    }

    private static String nonNull(String s) {
        return s == null ? "" : s;
    }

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

    private static JSONObject times(Cursor c) throws Exception {
        JSONObject e = new JSONObject();
        e.put("localCalendarId", c.getLong(4));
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
        return e;
    }

    private JSONObject read(Cursor c) throws Exception {
        JSONObject e = times(c);
        String cal = calendarSource(c.getLong(4));
        if (cal != null) e.put("calendar", cal);
        opt(e, "title", c, 5);
        opt(e, "description", c, 6);
        opt(e, "location", c, 7);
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
        putCreator(ch, c);
        ch.put("deleted", deleted);
        String body = deleted ? "deleted" : read(c).toString();
        if (!deleted) ch.put("event", new JSONObject(body));
        ch.put("localVersion", digest(body));
        return ch;
    }

    private static void putCreator(JSONObject o, Cursor c) throws Exception {
        if (c.isNull(17)) return;
        String pkg = c.getString(17);
        if (pkg == null || pkg.isEmpty()) return;
        o.put("createdBy", pkg);
        if (!c.isNull(18)) {
            String u = c.getString(18);
            if (u != null && !u.isEmpty()) {
                try {
                    o.put("user", Integer.parseInt(u));
                } catch (NumberFormatException ignored) {
                }
            }
        }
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
                        putCreator(o, c);
                        o.put("event", read(c));
                        out.put(o);
                    } while (out.length() < limit && c.moveToNext());
                }
            }
        }
        return new JSONObject().put("events", out).put("total", total);
    }

    /** Every calendar of the primary user, whichever account or app it belongs to. */
    JSONObject accounts(JSONObject p) throws Exception {
        JSONArray out = new JSONArray();
        boolean truncated = false;
        try (Cursor c = answered(cr.query(Calendars.CONTENT_URI, new String[] {Calendars._ID, Calendars.ACCOUNT_NAME, Calendars.ACCOUNT_TYPE,
                Calendars.CALENDAR_DISPLAY_NAME, Calendars.CALENDAR_COLOR, Calendars.CALENDAR_TIME_ZONE, Calendars.VISIBLE,
                Calendars.CALENDAR_ACCESS_LEVEL, Calendars.SYNC_EVENTS}, null, null, Calendars._ID))) {
            while (c.moveToNext()) {
                if (out.length() == CalendarPage.CALENDARS) {
                    truncated = true;
                    break;
                }
                String type = nonNull(c.getString(2));
                boolean local = CalendarContract.ACCOUNT_TYPE_LOCAL.equals(type) || Accounts.TYPE.equals(type);
                out.put(new JSONObject().put("localId", c.getLong(0))
                        .put("account", CalendarPage.cut(nonNull(c.getString(1)), CalendarPage.NAME))
                        .put("accountType", CalendarPage.cut(type, CalendarPage.NAME))
                        .put("name", CalendarPage.cut(nonNull(c.getString(3)), CalendarPage.NAME))
                        .put("color", String.format("#%06X", c.getInt(4) & 0xFFFFFF))
                        .put("timezone", CalendarPage.cut(nonNull(c.getString(5)), CalendarPage.NAME))
                        .put("visible", c.getInt(6) == 1)
                        .put("readOnly", c.getInt(7) < Calendars.CAL_ACCESS_CONTRIBUTOR)
                        .put("synced", local || c.getInt(8) == 1));
            }
        }
        return new JSONObject().put("calendars", out).put("truncated", truncated);
    }

    JSONObject events(JSONObject p) throws Exception {
        if (!p.has("calendar")) throw new Server.Failure("bad_params", "calendar is required");
        String calendar = String.valueOf(p.getLong("calendar"));
        String after = String.valueOf(Math.max(0, p.optLong("after", 0)));
        try (Cursor c = answered(cr.query(Calendars.CONTENT_URI, new String[] {Calendars._ID}, Calendars._ID + "=?", new String[] {calendar}, null))) {
            if (!c.moveToFirst()) throw new Server.Failure("not_found", "no calendar " + calendar);
        }
        CalendarPage page = new CalendarPage(Limits.limit(p));
        JSONArray out = new JSONArray();
        boolean more = false;
        try (Cursor c = answered(cr.query(Events.CONTENT_URI, EVENT_COLS,
                Events.CALENDAR_ID + "=? AND " + Events.DELETED + "=0 AND " + Events._ID + ">?", new String[] {calendar, after}, Events._ID))) {
            while (c.moveToNext()) {
                JSONObject e = times(c);
                opt(e, "rdate", c, 19);
                if (!c.isNull(20) && !c.isNull(21)) e.put("originalId", c.getLong(20)).put("originalStart", c.getLong(21));
                if (!c.isNull(5)) e.put("title", CalendarPage.cut(c.getString(5), CalendarPage.TITLE));
                if (!c.isNull(6)) e.put("description", CalendarPage.cut(c.getString(6), CalendarPage.NOTE));
                if (!c.isNull(7)) e.put("location", CalendarPage.cut(c.getString(7), CalendarPage.TITLE));
                if (!page.take(e.toString().length())) {
                    more = true;
                    break;
                }
                out.put(new JSONObject().put("localId", c.getLong(0)).put("event", e));
            }
        }
        return new JSONObject().put("events", out).put("more", more);
    }

    /** A provider that does not answer is a failure and not an empty calendar. */
    private static Cursor answered(Cursor c) throws Server.Failure {
        if (c == null) throw new Server.Failure("internal", "the calendar storage does not answer");
        return c;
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
