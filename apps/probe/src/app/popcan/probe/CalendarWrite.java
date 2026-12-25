package app.popcan.probe;

import android.content.ContentResolver;
import android.content.ContentUris;
import android.content.ContentValues;
import android.content.Context;
import android.net.Uri;
import android.provider.CalendarContract;
import android.provider.CalendarContract.Calendars;
import android.provider.CalendarContract.Events;
import android.util.Log;

/** Keeps calendars of accounts of its own, as a calendar app does. "drop" removes them again. */
final class CalendarWrite {
    private static final String LOCAL = "probe-local", REMOTE = "probe-remote", REMOTE_TYPE = "app.popcan.probe";
    private static final long START = 1_830_333_600_000L, HOUR = 3_600_000L, WEEK = 168 * HOUR;

    static void run(Context c, String id, String marker) {
        ContentResolver cr = c.getContentResolver();
        new Thread(() -> {
            try {
                cr.delete(as(Calendars.CONTENT_URI, LOCAL, CalendarContract.ACCOUNT_TYPE_LOCAL), Calendars.ACCOUNT_NAME + "=?", new String[] {LOCAL});
                cr.delete(as(Calendars.CONTENT_URI, REMOTE, REMOTE_TYPE), Calendars.ACCOUNT_NAME + "=?", new String[] {REMOTE});
                if (!"drop".equals(marker)) {
                    long local = calendar(cr, LOCAL, CalendarContract.ACCOUNT_TYPE_LOCAL, 0);
                    calendar(cr, REMOTE, REMOTE_TYPE, 0);
                    event(cr, local, marker, null);
                    long weekly = event(cr, local, marker + " weekly", "FREQ=WEEKLY;COUNT=3");
                    replace(cr, weekly, START + WEEK, Events.STATUS_CONFIRMED);
                    replace(cr, weekly, START + 2 * WEEK, Events.STATUS_CANCELED);
                    StringBuilder big = new StringBuilder();
                    while (big.length() < 20_000) big.append("0123456789");
                    for (int i = 0; i < 120; i++) event(cr, local, marker + " " + i + " " + big, null);
                }
                Log.i("PopcanProbe", "PROBE calendar " + id + " done");
            } catch (RuntimeException e) {
                Log.i("PopcanProbe", "PROBE calendar " + id + " error " + e);
            }
        }).start();
    }

    private static Uri as(Uri u, String account, String type) {
        return u.buildUpon().appendQueryParameter(CalendarContract.CALLER_IS_SYNCADAPTER, "true")
                .appendQueryParameter(Calendars.ACCOUNT_NAME, account).appendQueryParameter(Calendars.ACCOUNT_TYPE, type).build();
    }

    private static long calendar(ContentResolver cr, String account, String type, int synced) {
        ContentValues v = new ContentValues();
        v.put(Calendars.ACCOUNT_NAME, account);
        v.put(Calendars.ACCOUNT_TYPE, type);
        v.put(Calendars.OWNER_ACCOUNT, account);
        v.put(Calendars.NAME, account);
        v.put(Calendars.CALENDAR_DISPLAY_NAME, account);
        v.put(Calendars.CALENDAR_COLOR, 0xFF336699);
        v.put(Calendars.CALENDAR_TIME_ZONE, "Europe/Berlin");
        v.put(Calendars.VISIBLE, 0);
        v.put(Calendars.SYNC_EVENTS, synced);
        v.put(Calendars.CALENDAR_ACCESS_LEVEL, Calendars.CAL_ACCESS_OWNER);
        return ContentUris.parseId(cr.insert(as(Calendars.CONTENT_URI, account, type), v));
    }

    private static long event(ContentResolver cr, long calendar, String title, String rule) {
        ContentValues v = new ContentValues();
        v.put(Events.CALENDAR_ID, calendar);
        v.put(Events.TITLE, title);
        v.put(Events.DESCRIPTION, title);
        v.put(Events.DTSTART, START);
        v.put(Events.EVENT_TIMEZONE, "Europe/Berlin");
        if (rule == null) v.put(Events.DTEND, START + HOUR);
        else {
            v.put(Events.RRULE, rule);
            v.put(Events.DURATION, "PT1H");
        }
        return ContentUris.parseId(cr.insert(Events.CONTENT_URI, v));
    }

    /** Moves an occurrence by two hours or cancels it, as a calendar app does. */
    private static void replace(ContentResolver cr, long series, long start, int status) {
        ContentValues v = new ContentValues();
        v.put(Events.ORIGINAL_INSTANCE_TIME, start);
        v.put(Events.STATUS, status);
        if (status != Events.STATUS_CANCELED) {
            v.put(Events.DTSTART, start + 2 * HOUR);
            v.put(Events.DURATION, "PT1H");
            v.put(Events.AVAILABILITY, Events.AVAILABILITY_FREE);
        }
        cr.insert(ContentUris.withAppendedId(Events.CONTENT_EXCEPTION_URI, series), v);
    }
}
