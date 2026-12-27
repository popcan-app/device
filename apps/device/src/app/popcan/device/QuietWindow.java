package app.popcan.device;

import android.content.Context;
import android.os.SystemClock;
import android.util.Log;
import java.util.HashMap;
import java.util.Map;
import org.json.JSONArray;
import org.json.JSONObject;

/** A window of Chromium on a display nobody sees: without one Chromium may not run, has no network, or has not loaded a session. */
final class QuietWindow {
    private static final long LINGER_MS = 30_000, UP_MS = 20_000;
    private static final Map<String, QuietWindow> all = new HashMap<>();

    interface Use extends AutoCloseable {
        @Override
        void close();
    }

    private final int display, task;
    private int uses, turn;

    private QuietWindow(int display, int task) {
        this.display = display;
        this.task = task;
    }

    static Use open(Context c, String session) throws Exception {
        QuietWindow w;
        synchronized (all) {
            w = all.get(session);
            if (w != null && !Browser.running(c, w.task)) {
                w.release(c, session);
                w = null;
            }
            if (w == null) {
                int display = Displays.createHidden(c);
                boolean kept = false;
                try {
                    w = new QuietWindow(display, Browser.openQuiet(c, display, session));
                    all.put(session, w);
                    kept = true;
                } finally {
                    if (!kept) Displays.removeHidden(c, display);
                }
            }
            w.uses++;
            w.turn++;
        }
        QuietWindow of = w;
        Use use = () -> of.leave(c, session);
        boolean up = false;
        try {
            await(Sessions.slot(c, session));
            up = true;
            return use;
        } finally {
            if (!up) use.close();
        }
    }

    private static void await(String slot) throws Exception {
        long until = SystemClock.uptimeMillis() + UP_MS;
        do {
            if (hasPage(slot)) return;
            SystemClock.sleep(150);
        } while (SystemClock.uptimeMillis() < until);
        throw new Server.Failure("not_ready", "the browser did not start in time");
    }

    static boolean hasPage(String slot) throws Exception {
        JSONArray targets = Web.forward("targets", new JSONObject()).optJSONArray("targets");
        for (int i = 0; targets != null && i < targets.length(); i++) {
            JSONObject t = targets.getJSONObject(i);
            if ("page".equals(t.optString("type")) && slot.equals(t.optString("slot"))) return true;
        }
        return false;
    }

    private void leave(Context c, String session) {
        synchronized (all) {
            if (--uses > 0 || all.get(session) != this) return;
            int was = turn;
            Bg.handler().postDelayed(Bg.quiet("quiet browser window", () -> {
                synchronized (all) {
                    if (uses == 0 && turn == was && all.get(session) == this) release(c, session);
                }
                Sessions.sweepSoon(c);
            }), LINGER_MS);
        }
    }

    static boolean has(String session) {
        synchronized (all) {
            return all.containsKey(session);
        }
    }

    static void drop(Context c, String session) {
        synchronized (all) {
            QuietWindow w = all.get(session);
            if (w != null) w.release(c, session);
        }
    }

    private void release(Context c, String session) {
        all.remove(session, this);
        Browser.closeQuiet(c, task);
        Displays.removeHidden(c, display);
        Log.i(App.TAG, "quiet browser window " + task + " closed");
    }
}
