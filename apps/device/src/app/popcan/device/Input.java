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
    private static Method inject, setDisplay;

    private static synchronized void init() throws Exception {
        if (inject != null) return;
        inject = InputManager.class.getMethod("injectInputEvent", InputEvent.class, int.class);
        setDisplay = InputEvent.class.getMethod("setDisplayId", int.class);
    }

    private static void send(InputEvent e, int display, int mode) throws Exception {
        init();
        setDisplay.invoke(e, display);
        Object ok = inject.invoke(App.instance.getSystemService(InputManager.class), e, mode);
        if (!Boolean.TRUE.equals(ok)) throw new Server.Failure("rejected", "the input event was not injected");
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

    private static final class Pointer {
        final int id;
        final float x, y;

        Pointer(int id, float x, float y) {
            this.id = id;
            this.x = x;
            this.y = y;
        }
    }

    private static MotionEvent motion(long down, long now, int action, Pointer[] ps) {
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

    private static void line(int d, float x1, float y1, float x2, float y2, long ms) throws Exception {
        long down = SystemClock.uptimeMillis();
        send(motion(down, down, MotionEvent.ACTION_DOWN, new Pointer[] {new Pointer(0, x1, y1)}), d, MODE_WAIT_FOR_RESULT);
        long steps = Math.max(1, ms / FRAME_MS);
        for (long s = 1; s <= steps; s++) {
            float k = (float) s / steps;
            SystemClock.sleep(FRAME_MS);
            send(motion(down, SystemClock.uptimeMillis(), MotionEvent.ACTION_MOVE,
                    new Pointer[] {new Pointer(0, x1 + (x2 - x1) * k, y1 + (y2 - y1) * k)}), d, MODE_ASYNC);
        }
        send(motion(down, SystemClock.uptimeMillis(), MotionEvent.ACTION_UP, new Pointer[] {new Pointer(0, x2, y2)}), d,
                MODE_WAIT_FOR_RESULT);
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
            long down = 0;
            for (int i = 0; i < events.length(); i++) {
                JSONObject e = events.getJSONObject(i);
                long delay = Math.max(0, Math.min(MAX_GESTURE_MS, e.optLong("delayMs", 0)));
                if (delay > 0) SystemClock.sleep(delay);
                JSONArray pa = e.getJSONArray("pointers");
                if (pa.length() == 0 || pa.length() > 10) throw new Server.Failure("bad_params", "1 to 10 pointers");
                Pointer[] ps = new Pointer[pa.length()];
                for (int k = 0; k < ps.length; k++) {
                    JSONObject o = pa.getJSONObject(k);
                    ps[k] = new Pointer(o.optInt("id", k), (float) o.getDouble("x"), (float) o.getDouble("y"));
                }
                int index = ps.length - 1;
                if (e.has("pointer")) {
                    for (int k = 0; k < ps.length; k++) if (ps[k].id == e.getInt("pointer")) index = k;
                }
                long now = SystemClock.uptimeMillis();
                String type = e.getString("type");
                int action;
                switch (type) {
                    case "down":
                        if (ps.length == 1) down = now;
                        action = ps.length == 1 ? MotionEvent.ACTION_DOWN
                                : MotionEvent.ACTION_POINTER_DOWN | (index << MotionEvent.ACTION_POINTER_INDEX_SHIFT);
                        break;
                    case "move":
                        action = MotionEvent.ACTION_MOVE;
                        break;
                    case "up":
                        action = ps.length == 1 ? MotionEvent.ACTION_UP
                                : MotionEvent.ACTION_POINTER_UP | (index << MotionEvent.ACTION_POINTER_INDEX_SHIFT);
                        break;
                    case "cancel":
                        action = MotionEvent.ACTION_CANCEL;
                        break;
                    default:
                        throw new Server.Failure("bad_params", "type is down, move, up or cancel");
                }
                if (down == 0) down = now;
                send(motion(down, now, action, ps), d, type.equals("move") ? MODE_ASYNC : MODE_WAIT_FOR_RESULT);
            }
        });
    }

    static JSONObject key(JSONObject p) throws Exception {
        int code = p.getInt("code"), meta = p.optInt("meta", 0), d = display(p);
        String action = p.optString("action", "press");
        return schedule(p, d, () -> {
            long now = SystemClock.uptimeMillis();
            if (!action.equals("up")) {
                send(new KeyEvent(now, now, KeyEvent.ACTION_DOWN, code, 0, meta, KeyCharacterMap.VIRTUAL_KEYBOARD, 0, 0,
                        InputDevice.SOURCE_KEYBOARD), d, MODE_WAIT_FOR_RESULT);
            }
            if (!action.equals("down")) {
                send(new KeyEvent(now, SystemClock.uptimeMillis(), KeyEvent.ACTION_UP, code, 0, meta, KeyCharacterMap.VIRTUAL_KEYBOARD,
                        0, 0, InputDevice.SOURCE_KEYBOARD), d, MODE_WAIT_FOR_RESULT);
            }
        });
    }
}
