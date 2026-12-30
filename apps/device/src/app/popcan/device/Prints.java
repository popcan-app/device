package app.popcan.device;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.database.Cursor;
import android.net.Uri;
import android.os.Bundle;
import android.os.SystemClock;
import org.json.JSONObject;

/** Tells the print spooler whether a print of a browser was asked for. */
public class Prints extends ContentProvider {
    private static final PrintTouch touch = new PrintTouch();

    static void called(String method, JSONObject p) {
        if (!PrintTouch.acts(method)) return;
        touch.note(PrintTouch.display(method, p.opt("display") instanceof Number ? (Integer) p.optInt("display") : null), SystemClock.elapsedRealtime());
    }

    @Override
    public boolean onCreate() {
        return true;
    }

    @Override
    public Bundle call(String method, String arg, Bundle in) {
        if (!"pay".equals(method) || in == null) return null;
        getContext().enforceCallingPermission("android.permission.BIND_PRINT_SPOOLER_SERVICE", "only the print spooler asks here");
        Bundle out = new Bundle();
        out.putBoolean("paid", touch.pay(in.getInt("display", 0), SystemClock.elapsedRealtime()));
        return out;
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
