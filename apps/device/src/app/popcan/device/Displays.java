package app.popcan.device;

import android.app.ActivityOptions;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ResolveInfo;
import android.graphics.Bitmap;
import android.graphics.PixelFormat;
import android.hardware.display.DisplayManager;
import android.hardware.display.VirtualDisplay;
import android.media.Image;
import android.media.ImageReader;
import android.os.Handler;
import android.os.HandlerThread;
import android.util.Base64;
import android.util.DisplayMetrics;
import android.view.Display;
import java.io.ByteArrayOutputStream;
import java.nio.ByteBuffer;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import org.json.JSONArray;
import org.json.JSONObject;

final class Displays {
    private static final int FLAG_PUBLIC = 1;
    private static final int FLAG_OWN_CONTENT_ONLY = 1 << 3;
    private static final int FLAG_SUPPORTS_TOUCH = 1 << 6;
    private static final int FLAG_DESTROY_CONTENT_ON_REMOVAL = 1 << 8;
    private static final int FLAG_SYSTEM_DECORATIONS = 1 << 9;
    private static final int FLAG_TRUSTED = 1 << 10;
    private static final int FLAG_OWN_FOCUS = 1 << 14;
    private static final int MAX_DISPLAYS = 8;
    private static final int MAX_SIDE = 4096;

    private static final class Owned {
        final VirtualDisplay display;
        final ImageReader reader;
        final HandlerThread thread;
        Image last;

        Owned(VirtualDisplay display, ImageReader reader, HandlerThread thread) {
            this.display = display;
            this.reader = reader;
            this.thread = thread;
        }
    }

    private static final Map<Integer, Owned> owned = new ConcurrentHashMap<>();

    static JSONObject create(Context c, JSONObject p) throws Exception {
        int w = p.optInt("width", 1080), h = p.optInt("height", 2400), dpi = p.optInt("dpi", 420);
        if (w < 64 || h < 64 || w > MAX_SIDE || h > MAX_SIDE || dpi < 72 || dpi > 960) {
            throw new Server.Failure("bad_params", "width and height 64 to " + MAX_SIDE + ", dpi 72 to 960");
        }
        if (owned.size() >= MAX_DISPLAYS) throw new Server.Failure("rejected", "at most " + MAX_DISPLAYS + " displays");
        String name = p.has("name") ? Limits.text(p, "name") : "popcan-" + (owned.size() + 1);
        int flags = FLAG_PUBLIC | FLAG_OWN_CONTENT_ONLY | FLAG_SUPPORTS_TOUCH | FLAG_DESTROY_CONTENT_ON_REMOVAL | FLAG_TRUSTED | FLAG_OWN_FOCUS;
        if (p.optBoolean("decorations")) flags |= FLAG_SYSTEM_DECORATIONS;
        HandlerThread t = new HandlerThread("popcan-display");
        t.start();
        ImageReader reader = ImageReader.newInstance(w, h, PixelFormat.RGBA_8888, 3);
        VirtualDisplay vd = c.getSystemService(DisplayManager.class).createVirtualDisplay(name, w, h, dpi, reader.getSurface(), flags);
        if (vd == null) {
            reader.close();
            t.quitSafely();
            throw new Server.Failure("rejected", "the display was not created");
        }
        Owned o = new Owned(vd, reader, t);
        reader.setOnImageAvailableListener(r -> {
            Image img = r.acquireLatestImage();
            if (img == null) return;
            synchronized (o) {
                if (o.last != null) o.last.close();
                o.last = img;
            }
        }, new Handler(t.getLooper()));
        int id = vd.getDisplay().getDisplayId();
        owned.put(id, o);
        return describe(vd.getDisplay());
    }

    static JSONObject remove(Context c, JSONObject p) throws Exception {
        int id = p.optInt("id", -1);
        if (!owned.containsKey(id)) throw new Server.Failure("not_found", "no Popcan display " + id);
        Browser.close(c, id);
        Owned o = owned.remove(id);
        if (o == null) throw new Server.Failure("not_found", "no Popcan display " + id);
        release(o);
        Input.forget(id);
        return new JSONObject();
    }

    private static void release(Owned o) {
        o.display.release();
        synchronized (o) {
            if (o.last != null) o.last.close();
            o.last = null;
        }
        o.reader.close();
        o.thread.quitSafely();
    }

    static JSONObject list(Context c) throws Exception {
        JSONArray out = new JSONArray();
        for (Display d : c.getSystemService(DisplayManager.class).getDisplays()) out.put(describe(d));
        return new JSONObject().put("displays", out);
    }

    private static JSONObject describe(Display d) throws Exception {
        DisplayMetrics m = new DisplayMetrics();
        d.getRealMetrics(m);
        return new JSONObject().put("id", d.getDisplayId()).put("name", d.getName()).put("width", m.widthPixels)
                .put("height", m.heightPixels).put("dpi", m.densityDpi).put("state", d.getState())
                .put("popcan", owned.containsKey(d.getDisplayId()));
    }

    static JSONObject launch(Context c, JSONObject p) throws Exception {
        int id = p.optInt("display", -1);
        if (c.getSystemService(DisplayManager.class).getDisplay(id) == null) throw new Server.Failure("not_found", "no display " + id);
        String pkg = Limits.id(p, "package");
        if (pkg.equals(Browser.CHROMIUM) && !p.has("activity")) {
            String url = p.has("url") ? Limits.text(p, "url") : "about:blank";
            JSONObject r = Browser.open(c, id, new Intent(Intent.ACTION_VIEW, android.net.Uri.parse(url)), null, p.optBoolean("newTask"));
            return r.put("component", Browser.WINDOW.flattenToShortString());
        }
        Browser.sawApp(pkg, id);
        Intent i;
        if (p.has("activity")) {
            i = new Intent(Intent.ACTION_MAIN).setComponent(new ComponentName(pkg, Limits.id(p, "activity")));
        } else {
            Intent q = new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER).setPackage(pkg);
            List<ResolveInfo> l = c.getPackageManager().queryIntentActivities(q, 0);
            if (l.isEmpty()) throw new Server.Failure("not_found", "no launcher activity in " + pkg);
            i = new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
                    .setComponent(new ComponentName(pkg, l.get(0).activityInfo.name));
        }
        i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        if (p.optBoolean("newTask")) i.addFlags(Intent.FLAG_ACTIVITY_MULTIPLE_TASK | Intent.FLAG_ACTIVITY_NEW_DOCUMENT);
        ActivityOptions o = ActivityOptions.makeBasic().setLaunchDisplayId(id);
        c.startActivity(i, o.toBundle());
        return new JSONObject().put("component", i.getComponent().flattenToShortString());
    }

    static JSONObject screenshot(JSONObject p) throws Exception {
        int id = p.optInt("id", -1);
        Bitmap b = frame(id);
        int max = p.optInt("maxSize", 0);
        if (max > 0 && Math.max(b.getWidth(), b.getHeight()) > max) {
            float k = (float) max / Math.max(b.getWidth(), b.getHeight());
            b = Bitmap.createScaledBitmap(b, Math.round(b.getWidth() * k), Math.round(b.getHeight() * k), true);
        }
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        b.compress(Bitmap.CompressFormat.PNG, 100, out);
        return new JSONObject().put("id", id).put("width", b.getWidth()).put("height", b.getHeight())
                .put("png", Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP));
    }

    static Bitmap frame(int id) throws Exception {
        Owned o = owned.get(id);
        if (o == null) throw new Server.Failure("not_found", "screenshots are taken of Popcan displays only");
        Bitmap b;
        synchronized (o) {
            if (o.last == null) throw new Server.Failure("not_ready", "no frame yet");
            Image.Plane pl = o.last.getPlanes()[0];
            int w = o.last.getWidth(), h = o.last.getHeight();
            int stride = pl.getRowStride() / pl.getPixelStride();
            Bitmap full = Bitmap.createBitmap(stride, h, Bitmap.Config.ARGB_8888);
            ByteBuffer buf = pl.getBuffer();
            buf.rewind();
            full.copyPixelsFromBuffer(buf);
            b = Bitmap.createBitmap(full, 0, 0, w, h);
        }
        return b;
    }
}
