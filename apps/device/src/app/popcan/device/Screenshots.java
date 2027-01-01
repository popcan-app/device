package app.popcan.device;

import android.app.ActivityManager;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Color;
import android.graphics.Paint;
import android.graphics.Rect;
import android.hardware.HardwareBuffer;
import android.hardware.display.DisplayManager;
import android.os.SystemClock;
import android.util.Base64;
import android.util.DisplayMetrics;
import android.util.Log;
import android.view.Display;
import java.io.ByteArrayOutputStream;
import java.lang.reflect.Method;
import java.util.List;
import org.json.JSONObject;

final class Screenshots {
    private static final int MAX_SIDE = 4096;
    private static Method wmsGet, syncListener, captureDisplay, getBuffer, asBitmap, getHwBuffer;
    private static Object withSecure;

    private Screenshots() {}

    static JSONObject take(JSONObject p) throws Exception {
        if (!p.has("id")) throw new Server.Failure("bad_params", "id is required");
        int id = p.optInt("id", -1);
        String format = p.optString("format", "png");
        if (!format.equals("png") && !format.equals("jpeg")) throw new Server.Failure("bad_params", "format: png or jpeg");
        int quality = p.optInt("quality", 80);
        if (quality < 1 || quality > 100) throw new Server.Failure("bad_params", "quality: 1 to 100");
        int max = p.has("maxSide") ? p.optInt("maxSide", 0) : p.optInt("maxSize", 0);
        if (max < 0 || max > MAX_SIDE) throw new Server.Failure("bad_params", "maxSide: 0 to " + MAX_SIDE);
        Bitmap raw = shown(id);
        Bitmap b = scale(raw, max);
        if (b != raw) raw.recycle();
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        if (format.equals("png")) b.compress(Bitmap.CompressFormat.PNG, 100, out);
        else b.compress(Bitmap.CompressFormat.JPEG, quality, out);
        int w = b.getWidth(), h = b.getHeight();
        b.recycle();
        return new JSONObject().put("id", id).put("width", w).put("height", h).put("format", format)
                .put(format, Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP));
    }

    private static synchronized void initCapture() throws Exception {
        if (captureDisplay != null) return;
        wmsGet = Class.forName("android.view.WindowManagerGlobal").getMethod("getWindowManagerService");
        Class<?> sc = Class.forName("android.window.ScreenCapture");
        Class<?> ca = Class.forName("android.window.ScreenCapture$CaptureArgs");
        Class<?> scl = Class.forName("android.window.ScreenCapture$ScreenCaptureListener");
        Class<?> sync = Class.forName("android.window.ScreenCapture$SynchronousScreenCaptureListener");
        Class<?> shb = Class.forName("android.window.ScreenCapture$ScreenshotHardwareBuffer");
        Class<?> cb = Class.forName("android.window.ScreenCapture$CaptureArgs$Builder");
        Object builder = cb.getConstructor().newInstance();
        cb.getMethod("setCaptureSecureLayers", boolean.class).invoke(builder, true);
        withSecure = cb.getMethod("build").invoke(builder);
        syncListener = sc.getMethod("createSyncCaptureListener");
        Object wms = wmsGet.invoke(null);
        captureDisplay = wms.getClass().getMethod("captureDisplay", int.class, ca, scl);
        getBuffer = sync.getMethod("getBuffer");
        asBitmap = shb.getMethod("asBitmap");
        getHwBuffer = shb.getMethod("getHardwareBuffer");
    }

    /** The display as the caller may see it: an agent gets black where an app shows something it marks as sensitive, unless reading is off. */
    static Bitmap shown(int id) throws Exception {
        if (!Agents.asking() || Reach.off()) return capture(id);
        long start = SystemClock.uptimeMillis();
        List<Rect> hidden = Ui.sensitiveAreas(id);
        Bitmap b = capture(id);
        hidden.addAll(Ui.sensitiveAreas(id));
        if (hidden.isEmpty()) return b;
        if (Ui.scrolling(id, start)) throw new Server.Failure("rejected", "a field the app marks as sensitive is moving; ask again when the screen stands still");
        DisplayMetrics m = new DisplayMetrics();
        App.instance.getSystemService(DisplayManager.class).getDisplay(id).getRealMetrics(m);
        Bitmap out = b.copy(Bitmap.Config.ARGB_8888, true);
        b.recycle();
        Canvas c = new Canvas(out);
        c.scale((float) out.getWidth() / m.widthPixels, (float) out.getHeight() / m.heightPixels);
        Paint black = new Paint();
        black.setColor(Color.BLACK);
        for (Rect r : hidden) c.drawRect(r.left - 1, r.top - 1, r.right + 1, r.bottom + 1, black);
        return out;
    }

    static Bitmap capture(int id) throws Exception {
        if (Screen.mirrors(id) || Displays.hidden(id)) throw new Server.Failure("not_found", "no display " + id);
        if (!Displays.owns(id) && id != Display.DEFAULT_DISPLAY) {
            App a = App.instance;
            if (a != null && a.getSystemService(DisplayManager.class).getDisplay(id) != null) {
                throw new Server.Failure("unsupported", "display " + id + " is neither the main screen nor a Popcan display");
            }
            throw new Server.Failure("not_found", "no display " + id);
        }
        if (Hwc.idle(id) && rendersWeb()) Hwc.wake(id);
        Hwc.boost(id);
        try {
            initCapture();
            Object wms = wmsGet.invoke(null);
            Object listener = syncListener.invoke(null);
            captureDisplay.invoke(wms, id, withSecure, listener);
            Object buf = getBuffer.invoke(listener);
            if (buf != null) {
                Bitmap hw = (Bitmap) asBitmap.invoke(buf);
                HardwareBuffer hb = (HardwareBuffer) getHwBuffer.invoke(buf);
                try {
                    if (hw != null) {
                        if (hw.getConfig() != Bitmap.Config.HARDWARE) return hw;
                        Bitmap sw = hw.copy(Bitmap.Config.ARGB_8888, false);
                        hw.recycle();
                        if (sw != null) return sw;
                    }
                } finally {
                    if (hb != null) hb.close();
                }
            }
        } catch (Exception e) {
            Log.w(App.TAG, "screenshot of display " + id + ": " + (e.getCause() != null ? e.getCause() : e));
        }
        throw new Server.Failure("not_ready", "no frame yet");
    }

    static boolean rendersWeb() {
        App a = App.instance;
        if (a == null) return false;
        List<ActivityManager.RunningAppProcessInfo> l = a.getSystemService(ActivityManager.class).getRunningAppProcesses();
        if (l != null) for (ActivityManager.RunningAppProcessInfo i : l) if (i.processName.contains(":sandboxed_process")) return true;
        return false;
    }

    static Bitmap scale(Bitmap b, int max) {
        if (max <= 0 || Math.max(b.getWidth(), b.getHeight()) <= max) return b;
        float k = (float) max / Math.max(b.getWidth(), b.getHeight());
        return Bitmap.createScaledBitmap(b, Math.max(1, Math.round(b.getWidth() * k)), Math.max(1, Math.round(b.getHeight() * k)), true);
    }
}
