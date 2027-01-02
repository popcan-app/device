package app.popcan.device;

import android.content.ContentProvider;
import android.content.ContentValues;
import android.database.Cursor;
import android.net.Uri;
import android.os.Bundle;
import android.os.SystemClock;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import org.json.JSONArray;
import org.json.JSONObject;

/** Tells the print spooler whether a print of a browser was asked for. */
public class Prints extends ContentProvider {
    private static final PrintTouch touch = new PrintTouch();

    /** Counts a call before it is carried out, because a page may print before the call returns. */
    static Server.Handler counted(String method, Server.Handler h) {
        if (!PrintTouch.acts(method)) return h;
        return p -> {
            List<String> events = new ArrayList<>();
            JSONArray all = p.optJSONArray("events");
            for (int i = 0; all != null && i < all.length(); i++) if (all.optJSONObject(i) != null) events.add(all.getJSONObject(i).optString("type"));
            if (!PrintTouch.begins(method, p.optString("action"), events)) return h.handle(p);
            Set<Integer> on = displays(method, p);
            Starts.touched(on);
            PrintTouch.Act act = touch.note(on, SystemClock.elapsedRealtime());
            try {
                return h.handle(p);
            } catch (Server.Failure f) {
                if (PrintTouch.nothingDone(f.code)) touch.undo(act);
                throw f;
            }
        };
    }

    /** For the calls that learn only on their way where they act. */
    static void acted(Set<Integer> displays) {
        Starts.touched(displays);
        touch.note(displays, SystemClock.elapsedRealtime());
    }

    private static Set<Integer> displays(String method, JSONObject p) throws Exception {
        if (method.startsWith("ime.") && !p.has("display")) return Agents.shownOn(App.instance, Ime.boundUid());
        if (!method.startsWith("notifications.")) return Set.of(p.optInt("display", 0));
        Set<Integer> out = new HashSet<>(AgentPolicy.typedOn(Agents.shown(App.instance), AgentPolicy.ofKey(p.optString("key")), p.optInt("user", 0)));
        out.add(0);
        return out;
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
