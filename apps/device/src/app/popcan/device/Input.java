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
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;
import org.json.JSONArray;
import org.json.JSONObject;

final class Input {
    private static final int MODE_ASYNC = 0;
    private static final int MODE_WAIT_FOR_RESULT = 1;
    private static final int FRAME_MS = 8;
    private static final long MAX_GESTURE_MS = 60_000;
    private static final Map<Integer, ExecutorService> workers = new ConcurrentHashMap<>();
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
    private static Method inject, setDisplay;

    private static synchronized void init() throws Exception {
        if (inject != null) return;
        inject = InputManager.class.getMethod("injectInputEvent", InputEvent.class, int.class);
        setDisplay = InputEvent.class.getMethod("setDisplayId", int.class);
    }

    private static boolean deliver(InputEvent e, int display, int mode) throws Exception {
        init();
        setDisplay.invoke(e, display);
        return Boolean.TRUE.equals(inject.invoke(App.instance.getSystemService(InputManager.class), e, mode));
    }

    private static Server.Failure rejected() {
        return new Server.Failure("rejected", "the input event was not delivered: no window takes it there, or its app did not answer");
    }

    private static void send(InputEvent e, int display, int mode) throws Exception {
        if (!deliver(e, display, mode)) throw rejected();
    }

    static void forget(int display) {
        ExecutorService w = workers.remove(display);
        if (w != null) w.shutdownNow();
    }

    private interface Gesture {
        void run() throws Exception;
    }

    private static JSONObject schedule(JSONObject p, int display, Gesture g) throws Exception {
        ExecutorService w = workers.computeIfAbsent(display, d -> Executors.newSingleThreadExecutor());
        Future<?> f = w.submit(() -> {
            g.run();
            return null;
        });
        if (!p.optBoolean("wait", true)) return new JSONObject().put("queued", true);
        try {
            f.get(MAX_GESTURE_MS, TimeUnit.MILLISECONDS);
        } catch (java.util.concurrent.ExecutionException e) {
            Throwable c = e.getCause();
            if (c instanceof Exception) throw (Exception) c;
            throw e;
        }
        return new JSONObject();
    }

    private static int display(JSONObject p) {
        return p.optInt("display", 0);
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

    private static Pointers.Stroke stroke(int d) {
        return new Pointers.Stroke((down, now, action, ps, wait) -> deliver(motion(down, now, action, ps), d, wait ? MODE_WAIT_FOR_RESULT : MODE_ASYNC));
    }

    private static void step(Pointers.Stroke s, int action, Pointers.P[] ps, boolean wait) throws Exception {
        if (!Pointers.starts(action)) {
            if (!s.send(SystemClock.uptimeMillis(), action, ps, wait)) throw rejected();
            return;
        }
        long since = System.currentTimeMillis() - 10;
        if (!s.press(CLOCK, action, ps, wait)) throw obscured(since);
    }

    private static Server.Failure obscured(long since) {
        Occlusion.Found f;
        try {
            JSONObject r = DataHelper.call(new JSONObject().put("op", "logs").put("follow", false).put("since", since).put("max", 200)
                    .put("uids", new JSONArray().put(android.os.Process.SYSTEM_UID)).put("tags", new JSONArray().put(Occlusion.TAG))
                    .put("buffers", new JSONArray().put("main").put("system")), 5000);
            JSONArray entries = r.optJSONArray("entries");
            java.util.List<String> lines = new java.util.ArrayList<>();
            for (int i = 0; entries != null && i < entries.length(); i++) lines.add(entries.getJSONObject(i).optString("message"));
            f = Occlusion.parse(lines);
        } catch (Exception e) {
            return rejected();
        }
        if (f == null) return rejected();
        try {
            return new Server.Failure("rejected", Occlusion.describe(f, Pointers.SETTLE_MS), "obscured",
                    new JSONObject().put("uid", f.uid).put("package", f.pkg).put("window", f.window));
        } catch (org.json.JSONException e) {
            return rejected();
        }
    }

    private static Pointers.P[] one(float x, float y) {
        return new Pointers.P[] {new Pointers.P(0, x, y)};
    }

    private static void line(int d, float x1, float y1, float x2, float y2, long ms) throws Exception {
        Pointers.Stroke s = stroke(d);
        try {
            step(s, MotionEvent.ACTION_DOWN, one(x1, y1), true);
            long steps = Math.max(1, ms / FRAME_MS);
            for (long i = 1; i <= steps; i++) {
                float k = (float) i / steps;
                SystemClock.sleep(FRAME_MS);
                step(s, MotionEvent.ACTION_MOVE, one(x1 + (x2 - x1) * k, y1 + (y2 - y1) * k), false);
            }
            step(s, MotionEvent.ACTION_UP, one(x2, y2), true);
        } catch (Exception e) {
            s.abandon(SystemClock.uptimeMillis());
            throw e;
        }
    }

    static JSONObject tap(JSONObject p) throws Exception {
        float x = (float) p.getDouble("x"), y = (float) p.getDouble("y");
        long ms = Math.max(0, Math.min(MAX_GESTURE_MS, p.optLong("ms", 50)));
        return schedule(p, display(p), () -> line(display(p), x, y, x, y, ms));
    }

    static JSONObject swipe(JSONObject p) throws Exception {
        float x1 = (float) p.getDouble("x1"), y1 = (float) p.getDouble("y1");
        float x2 = (float) p.getDouble("x2"), y2 = (float) p.getDouble("y2");
        long ms = Math.max(1, Math.min(MAX_GESTURE_MS, p.optLong("ms", 300)));
        return schedule(p, display(p), () -> line(display(p), x1, y1, x2, y2, ms));
    }

    static JSONObject touch(JSONObject p) throws Exception {
        JSONArray events = Limits.items(p, "events");
        int d = display(p);
        return schedule(p, d, () -> {
            Pointers.Stroke s = stroke(d);
            try {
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
                    step(s, action, ps, !type.equals("move"));
                }
            } catch (Exception x) {
                s.abandon(SystemClock.uptimeMillis());
                throw x;
            }
        });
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
            }
        });
    }
}
