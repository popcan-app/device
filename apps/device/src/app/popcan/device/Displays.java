package app.popcan.device;

import android.app.ActivityOptions;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.graphics.PixelFormat;
import android.hardware.display.DisplayManager;
import android.hardware.display.VirtualDisplay;
import android.media.Image;
import android.media.ImageReader;
import android.os.Bundle;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.UserHandle;
import android.util.DisplayMetrics;
import android.view.Display;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;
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
    private static final int MAX_DISPLAYS = 16;
    private static final int MAX_SIDE = 4096;

    private static final class Owned {
        final VirtualDisplay display;
        final ImageReader sink;

        Owned(VirtualDisplay display, ImageReader sink) {
            this.display = display;
            this.sink = sink;
        }
    }

    private static final Map<Integer, Owned> owned = new ConcurrentHashMap<>(), hidden = new ConcurrentHashMap<>();
    private static final AtomicInteger names = new AtomicInteger();
    private static Handler sinks;

    // SurfaceFlinger gives no touches to the windows of a display without a surface, and its
    // size there is the surface's, not the display's: one pixel is all it renders.
    private static synchronized ImageReader sink() {
        if (sinks == null) {
            HandlerThread t = new HandlerThread("popcan-display-sink");
            t.start();
            sinks = new Handler(t.getLooper());
        }
        ImageReader r = ImageReader.newInstance(1, 1, PixelFormat.RGBA_8888, 2);
        r.setOnImageAvailableListener(Displays::discard, sinks);
        return r;
    }

    private static void discard(ImageReader r) {
        try (Image i = r.acquireLatestImage()) {
        } catch (IllegalStateException ignored) {
        }
    }

    static JSONObject create(Context c, JSONObject p) throws Exception {
        int w = p.optInt("width", 1080), h = p.optInt("height", 2400), dpi = p.optInt("dpi", 420);
        if (w < 64 || h < 64 || w > MAX_SIDE || h > MAX_SIDE || dpi < 72 || dpi > 960) {
            throw new Server.Failure("bad_params", "width and height 64 to " + MAX_SIDE + ", dpi 72 to 960");
        }
        if (owned.size() >= MAX_DISPLAYS) throw new Server.Failure("rejected", "at most " + MAX_DISPLAYS + " displays");
        String name = p.has("name") ? Limits.text(p, "name") : "popcan-" + names.incrementAndGet();
        int flags = FLAG_PUBLIC | FLAG_OWN_CONTENT_ONLY | FLAG_SUPPORTS_TOUCH | FLAG_DESTROY_CONTENT_ON_REMOVAL | FLAG_TRUSTED | FLAG_OWN_FOCUS;
        if (p.optBoolean("decorations")) flags |= FLAG_SYSTEM_DECORATIONS;
        return describe(create(c, name, w, h, dpi, flags, owned));
    }

    private static Display create(Context c, String name, int w, int h, int dpi, int flags, Map<Integer, Owned> into) throws Server.Failure {
        ImageReader sink = sink();
        VirtualDisplay vd = null;
        boolean kept = false;
        try {
            vd = c.getSystemService(DisplayManager.class).createVirtualDisplay(name, w, h, dpi, sink.getSurface(), flags);
            if (vd == null) throw new Server.Failure("rejected", "the display was not created");
            Display d = vd.getDisplay();
            into.put(d.getDisplayId(), new Owned(vd, sink));
            kept = true;
            return d;
        } finally {
            if (!kept) {
                if (vd != null) vd.release();
                sink.close();
            }
        }
    }

    static JSONObject remove(Context c, JSONObject p) throws Exception {
        int id = p.optInt("id", -1);
        if (!owned.containsKey(id)) throw new Server.Failure("not_found", "no Popcan display " + id);
        Browser.closeAll(c, id);
        Owned o = owned.remove(id);
        if (o == null) throw new Server.Failure("not_found", "no Popcan display " + id);
        Input.forget(id);
        o.display.release();
        o.sink.close();
        Input.forget(id);
        return new JSONObject();
    }

    /** A display for Popcan's own work: no caller sees it, nothing on it takes the focus. */
    static int createHidden(Context c) throws Server.Failure {
        int flags = FLAG_PUBLIC | FLAG_OWN_CONTENT_ONLY | FLAG_DESTROY_CONTENT_ON_REMOVAL | FLAG_TRUSTED | FLAG_OWN_FOCUS;
        return create(c, "popcan-hidden", 720, 1280, 320, flags, hidden).getDisplayId();
    }

    static void removeHidden(Context c, int id) {
        Owned o = hidden.remove(id);
        if (o == null) return;
        o.display.release();
        o.sink.close();
    }

    static boolean hidden(int id) {
        return hidden.containsKey(id);
    }

    static JSONObject list(Context c) throws Exception {
        JSONArray out = new JSONArray();
        for (Display d : c.getSystemService(DisplayManager.class).getDisplays()) {
            if (!Screen.mirrors(d.getDisplayId()) && !hidden(d.getDisplayId())) out.put(describe(d));
        }
        return new JSONObject().put("displays", out);
    }

    private static JSONObject describe(Display d) throws Exception {
        DisplayMetrics m = new DisplayMetrics();
        d.getRealMetrics(m);
        return new JSONObject().put("id", d.getDisplayId()).put("name", d.getName()).put("width", m.widthPixels)
                .put("height", m.heightPixels).put("dpi", m.densityDpi).put("state", d.getState())
                .put("popcan", owned.containsKey(d.getDisplayId()));
    }

    @SuppressWarnings("unchecked")
    private static List<ResolveInfo> queryUser(PackageManager pm, Intent q, int user) throws Exception {
        if (user == 0) return pm.queryIntentActivities(q, 0);
        UserHandle uh = (UserHandle) UserHandle.class.getMethod("of", int.class).invoke(null, user);
        return (List<ResolveInfo>) PackageManager.class.getMethod("queryIntentActivitiesAsUser", Intent.class, int.class, UserHandle.class)
                .invoke(pm, q, 0, uh);
    }

    static void startForUser(Context c, Intent i, Bundle opts, int user) throws Exception {
        if (user == 0) {
            c.startActivity(i, opts);
            return;
        }
        UserHandle uh = (UserHandle) UserHandle.class.getMethod("of", int.class).invoke(null, user);
        Context.class.getMethod("startActivityAsUser", Intent.class, Bundle.class, UserHandle.class).invoke(c, i, opts, uh);
    }

    static JSONObject launch(Context c, JSONObject p) throws Exception {
        int id = p.optInt("display", -1);
        if (!exists(c, id)) throw new Server.Failure("not_found", "no display " + id);
        int user = Apps.user(p);
        if (user != 0) Profiles.require(c, user);
        if (p.has("uri")) return Intents.view(c, id, user, p);
        String pkg = Limits.id(p, "package");
        if (pkg.equals(Browser.CHROMIUM) && user == 0 && (!p.has("activity") || p.optBoolean("newTask") && Agents.asking())) {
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
            List<ResolveInfo> l = queryUser(c.getPackageManager(), q, user);
            if (l.isEmpty()) throw new Server.Failure("not_found", "no launcher activity in " + pkg);
            i = new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
                    .setComponent(new ComponentName(pkg, l.get(0).activityInfo.name));
        }
        i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        if (p.optBoolean("newTask")) i.addFlags(Intent.FLAG_ACTIVITY_MULTIPLE_TASK | Intent.FLAG_ACTIVITY_NEW_DOCUMENT);
        ActivityOptions o = ActivityOptions.makeBasic().setLaunchDisplayId(id);
        Hwc.boost(id);
        Starts.watch(c, i.getComponent(), user, id);
        startForUser(c, i, o.toBundle(), user);
        JSONObject out = new JSONObject().put("component", i.getComponent().flattenToShortString());
        if (user != 0) out.put("user", user);
        return out;
    }

    static JSONObject screenshot(JSONObject p) throws Exception {
        return Screenshots.take(p);
    }

    static boolean owns(int id) {
        return owned.containsKey(id);
    }

    static boolean exists(Context c, int id) {
        return !Screen.mirrors(id) && !hidden(id) && c.getSystemService(DisplayManager.class).getDisplay(id) != null;
    }
}
