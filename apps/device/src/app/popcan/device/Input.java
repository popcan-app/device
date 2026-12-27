package app.popcan.device;

import android.hardware.input.InputManager;
import android.os.SystemClock;
import android.view.InputDevice;
import android.view.InputEvent;
import android.view.KeyCharacterMap;
import android.view.KeyEvent;
import android.view.MotionEvent;
import java.lang.reflect.Method;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;
import org.json.JSONArray;
import org.json.JSONObject;

final class Input {
    private static final int MODE_ASYNC = 0;
    private static final int MODE_WAIT_FOR_RESULT = 1;
    private static final int FRAME_MS = 8;
    private static final long AFTER_MS = 1500;
    private static final long MAX_GESTURE_MS = 60_000;
    private static final int LOG_MS = 3000, LOG_LAG_MS = 30;
    private static final Map<Integer, Lane> lanes = new ConcurrentHashMap<>();
    private static final Map<Integer, Long> backs = new ConcurrentHashMap<>();
    private static final Pointers.Clock CLOCK = new Pointers.Clock() {
        @Override
        public long now() {
            return SystemClock.uptimeMillis();
        }

        @Override
        public void sleep(long ms) {
            SystemClock.sleep(ms);
        }
    };
    private static Method inject, injectTo, setDisplay, sync;

    private static synchronized void init() throws Exception {
        if (inject != null) return;
        inject = InputManager.class.getMethod("injectInputEvent", InputEvent.class, int.class);
        injectTo = InputManager.class.getMethod("injectInputEvent", InputEvent.class, int.class, int.class);
        setDisplay = InputEvent.class.getMethod("setDisplayId", int.class);
    }

    private static boolean deliver(InputEvent e, int display, int mode) throws Exception {
        return deliver(e, display, mode, -1);
    }

    private static boolean deliver(InputEvent e, int display, int mode, int uid) throws Exception {
        init();
        setDisplay.invoke(e, display);
        InputManager im = App.instance.getSystemService(InputManager.class);
        if (uid < 0) return Boolean.TRUE.equals(inject.invoke(im, e, mode));
        try {
            return Boolean.TRUE.equals(injectTo.invoke(im, e, mode, uid));
        } catch (java.lang.reflect.InvocationTargetException x) {
            if (x.getCause() instanceof IllegalArgumentException) throw new Pointers.Mismatch();
            throw x;
        }
    }

    private static void still() {
        try {
            Object wm = Class.forName("android.view.WindowManagerGlobal").getMethod("getWindowManagerService").invoke(null);
            synchronized (Input.class) {
                if (sync == null) sync = wm.getClass().getMethod("syncInputTransactions", boolean.class);
            }
            sync.invoke(wm, true);
        } catch (Exception e) {
            android.util.Log.w("PopcanInput", "the end of the animations is not known", e);
        }
    }

    private static int topUid(int display) {
        try {
            for (android.app.ActivityManager.RunningTaskInfo t : App.instance.getSystemService(android.app.ActivityManager.class).getRunningTasks(100)) {
                if (Browser.display(t) != display) continue;
                if (t.topActivity == null) return -1;
                int user = Browser.user(t);
                String pkg = t.topActivity.getPackageName();
                if (user == 0) return App.instance.getPackageManager().getPackageUid(pkg, 0);
                return (Integer) android.content.pm.PackageManager.class.getMethod("getPackageUidAsUser", String.class, int.class, int.class)
                        .invoke(App.instance.getPackageManager(), pkg, 0, user);
            }
        } catch (Exception ignored) {
        }
        return -1;
    }

    private static Server.Failure rejected() {
        return new Server.Failure("rejected", "the input event was not delivered: no window takes it there, or its app did not answer");
    }

    private static void send(InputEvent e, int display, int mode) throws Exception {
        if (!deliver(e, display, mode)) throw rejected();
    }

    static void forget(int display) {
        Lane l = lanes.remove(display);
        if (l != null) l.close();
        backs.remove(display);
    }

    private interface Gesture {
        void run() throws Exception;
    }

    private static JSONObject schedule(JSONObject p, int display, Gesture g) throws Exception {
        return schedule(p, display, null, 0, true, g);
    }

    private static JSONObject schedule(JSONObject p, int display, FirstTouch first, long delay, boolean own, Gesture g) throws Exception {
        Hwc.boost(display);
        if (own && !Agents.asking()) Browser.touched(App.instance, display);
        Agents.Job job = Agents.carry(() -> {
            Agents.screen(display);
            g.run();
        });
        Lane lane = lanes.computeIfAbsent(display, d -> new Lane());
        if (!Displays.exists(App.instance, display)) forget(display);
        long patience = FirstTouch.patience(lane.busy(), delay);
        try {
            Future<Void> f = lane.submit(first, () -> {
                job.run();
                if (Screenshots.rendersWeb()) Hwc.hold(display, AFTER_MS);
                return null;
            });
            if (!p.optBoolean("wait", true)) {
                JSONObject out = new JSONObject().put("queued", true);
                if (first != null && !first.await(patience)) out.put("pending", true);
                return out;
            }
            f.get(MAX_GESTURE_MS, TimeUnit.MILLISECONDS);
        } catch (Lane.Gone | java.util.concurrent.CancellationException e) {
            throw new Server.Failure("not_found", "display " + display + " was removed");
        } catch (java.util.concurrent.ExecutionException e) {
            Throwable c = e.getCause();
            if (c instanceof Exception) throw (Exception) c;
            throw e;
        }
        return new JSONObject();
    }

    private static boolean settles(JSONObject p) {
        return p.optBoolean("wait", true);
    }

    private static int display(JSONObject p) throws Server.Failure {
        int d = p.optInt("display", 0);
        if (!Displays.exists(App.instance, d)) throw new Server.Failure("not_found", "no display " + d);
        return d;
    }

    private static MotionEvent motion(long down, long now, int action, Pointers.P[] ps) {
        MotionEvent.PointerProperties[] props = new MotionEvent.PointerProperties[ps.length];
        MotionEvent.PointerCoords[] coords = new MotionEvent.PointerCoords[ps.length];
        for (int i = 0; i < ps.length; i++) {
            props[i] = new MotionEvent.PointerProperties();
            props[i].id = ps[i].id;
            props[i].toolType = MotionEvent.TOOL_TYPE_FINGER;
            coords[i] = new MotionEvent.PointerCoords();
            coords[i].x = ps[i].x;
            coords[i].y = ps[i].y;
            coords[i].pressure = 1f;
            coords[i].size = 1f;
        }
        return MotionEvent.obtain(down, now, action, ps.length, props, coords, 0, 0, 1f, 1f,
                KeyCharacterMap.VIRTUAL_KEYBOARD, 0, InputDevice.SOURCE_TOUCHSCREEN, 0);
    }

    private static Pointers.Sink sink(int d) {
        return (down, now, action, ps, wait, uid) -> deliver(motion(down, now, action, ps), d, wait ? MODE_WAIT_FOR_RESULT : MODE_ASYNC, uid);
    }

    private static void gesture(int d, boolean settle, Pointers.Body body) throws Exception {
        try {
            Long back = backs.get(d);
            boolean closing = back != null && SystemClock.uptimeMillis() - back < Pointers.SETTLE_MS;
            if (settle) still();
            Pointers.gesture(sink(d), CLOCK, settle ? topUid(d) : -1, closing, body);
        } catch (Pointers.Lost l) {
            throw rejected();
        }
    }

    private static void step(Pointers.Stroke s, int display, int action, Pointers.P[] ps, boolean wait, boolean settle, FirstTouch first) throws Exception {
        Hwc.boost(display);
        if (!settle || !Pointers.starts(action)) {
            if (!s.follow(CLOCK, action, ps, wait)) throw rejected();
            first.landed();
            return;
        }
        Cover c = new Cover(ps);
        int r = s.press(CLOCK, action, ps, wait, c);
        if (r == Pointers.LANDED) return;
        if (r == Pointers.REFUSED || c.found == null) throw rejected();
        JSONObject o;
        try {
            o = new JSONObject().put("uid", c.found.uid).put("package", c.found.pkg).put("window", c.found.window);
        } catch (org.json.JSONException e) {
            throw rejected();
        }
        throw new Server.Failure("rejected", Occlusion.describe(c.found), "obscured", o);
    }

    private static final class Cover implements Pointers.Cover {
        private final Pointers.P[] at;
        private final long since = System.currentTimeMillis() - 10;
        Occlusion.Found found;
        boolean gone, starting;

        Cover(Pointers.P[] at) {
            this.at = at;
        }

        @Override
        public int check() {
            read();
            if (found == null && !gone && !starting) {
                SystemClock.sleep(LOG_LAG_MS);
                read();
            }
            if (found != null) return COVERED;
            if (starting) return STARTING;
            return gone ? GONE : UNKNOWN;
        }

        @Override
        public void settle() {
            still();
        }

        private void read() {
            found = null;
            gone = false;
            starting = false;
            try {
                JSONObject r = DataHelper.call(new JSONObject().put("op", "logs").put("follow", false).put("since", since).put("max", 200)
                        .put("uids", new JSONArray().put(android.os.Process.SYSTEM_UID)).put("tags", new JSONArray().put(Occlusion.TAG))
                        .put("buffers", new JSONArray().put("main").put("system")), LOG_MS);
                JSONArray entries = r.optJSONArray("entries");
                java.util.List<String> lines = new java.util.ArrayList<>();
                for (int i = 0; entries != null && i < entries.length(); i++) lines.add(entries.getJSONObject(i).optString("message"));
                found = Occlusion.find(lines, at);
                gone = Occlusion.gone(lines);
                starting = Occlusion.starting(lines);
            } catch (Exception e) {
                found = null;
            }
        }
    }

    private static Pointers.P[] one(float x, float y) {
        return new Pointers.P[] {new Pointers.P(0, x, y)};
    }

    private static void line(int d, float x1, float y1, float x2, float y2, long ms, boolean settle, FirstTouch first) throws Exception {
        gesture(d, settle, s -> {
            step(s, d, MotionEvent.ACTION_DOWN, one(x1, y1), true, settle, first);
            long steps = Math.max(1, ms / FRAME_MS);
            for (long i = 1; i <= steps; i++) {
                float k = (float) i / steps;
                SystemClock.sleep(FRAME_MS);
                step(s, d, MotionEvent.ACTION_MOVE, one(x1 + (x2 - x1) * k, y1 + (y2 - y1) * k), false, settle, first);
                if (x1 != x2 || y1 != y2) Ui.dragged(d);
            }
            step(s, d, MotionEvent.ACTION_UP, one(x2, y2), true, settle, first);
        });
    }

    static JSONObject tap(JSONObject p) throws Exception {
        float x = (float) p.getDouble("x"), y = (float) p.getDouble("y");
        long ms = Math.max(0, Math.min(MAX_GESTURE_MS, p.optLong("ms", 50)));
        int d = display(p);
        FirstTouch first = new FirstTouch();
        return schedule(p, d, first, 0, true, () -> line(d, x, y, x, y, ms, settles(p), first));
    }

    static JSONObject swipe(JSONObject p) throws Exception {
        float x1 = (float) p.getDouble("x1"), y1 = (float) p.getDouble("y1");
        float x2 = (float) p.getDouble("x2"), y2 = (float) p.getDouble("y2");
        long ms = Math.max(1, Math.min(MAX_GESTURE_MS, p.optLong("ms", 300)));
        int d = display(p);
        FirstTouch first = new FirstTouch();
        return schedule(p, d, first, 0, true, () -> line(d, x1, y1, x2, y2, ms, settles(p), first));
    }

    static JSONObject touch(JSONObject p) throws Exception {
        JSONArray events = Limits.items(p, "events");
        int d = display(p);
        boolean settle = settles(p);
        FirstTouch first = new FirstTouch();
        JSONObject opening = events.optJSONObject(0);
        boolean starts = opening != null && "down".equals(opening.optString("type"));
        return schedule(p, d, starts ? first : null, starts ? opening.optLong("delayMs", 0) : 0, starts, () -> gesture(d, settle, s -> {
            for (int i = 0; i < events.length(); i++) {
                JSONObject e = events.getJSONObject(i);
                long delay = Math.max(0, Math.min(MAX_GESTURE_MS, e.optLong("delayMs", 0)));
                if (delay > 0) SystemClock.sleep(delay);
                JSONArray pa = e.getJSONArray("pointers");
                if (pa.length() == 0 || pa.length() > 10) throw new Server.Failure("bad_params", "1 to 10 pointers");
                Pointers.P[] ps = new Pointers.P[pa.length()];
                for (int k = 0; k < ps.length; k++) {
                    JSONObject o = pa.getJSONObject(k);
                    ps[k] = new Pointers.P(o.optInt("id", k), (float) o.getDouble("x"), (float) o.getDouble("y"));
                }
                int index = ps.length - 1;
                if (e.has("pointer")) {
                    for (int k = 0; k < ps.length; k++) if (ps[k].id == e.getInt("pointer")) index = k;
                }
                String type = e.getString("type");
                int action;
                try {
                    action = Pointers.action(type, ps.length, index);
                } catch (IllegalArgumentException x) {
                    throw new Server.Failure("bad_params", x.getMessage());
                }
                step(s, d, action, ps, !type.equals("move"), settle, first);
                if (type.equals("move")) Ui.dragged(d);
            }
        }));
    }

    static JSONObject key(JSONObject p) throws Exception {
        int code = p.getInt("code"), meta = p.optInt("meta", 0), d = display(p);
        String action = p.optString("action", "press");
        return schedule(p, d, () -> {
            long now = SystemClock.uptimeMillis();
            if (!action.equals("up")) {
                try {
                    send(new KeyEvent(now, now, KeyEvent.ACTION_DOWN, code, 0, meta, KeyCharacterMap.VIRTUAL_KEYBOARD, 0, 0,
                            InputDevice.SOURCE_KEYBOARD), d, MODE_WAIT_FOR_RESULT);
                } catch (Server.Failure f) {
                    try {
                        send(new KeyEvent(now, SystemClock.uptimeMillis(), KeyEvent.ACTION_UP, code, 0, meta, KeyCharacterMap.VIRTUAL_KEYBOARD,
                                0, KeyEvent.FLAG_CANCELED, InputDevice.SOURCE_KEYBOARD), d, MODE_ASYNC);
                    } catch (Exception ignored) {
                    }
                    throw f;
                }
            }
            if (!action.equals("down")) {
                send(new KeyEvent(now, SystemClock.uptimeMillis(), KeyEvent.ACTION_UP, code, 0, meta, KeyCharacterMap.VIRTUAL_KEYBOARD,
                        0, 0, InputDevice.SOURCE_KEYBOARD), d, MODE_WAIT_FOR_RESULT);
                if (code == KeyEvent.KEYCODE_BACK || code == KeyEvent.KEYCODE_ESCAPE) backs.put(d, SystemClock.uptimeMillis());
            }
        });
    }
}
