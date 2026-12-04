package app.popcan.device;

import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.drawable.Drawable;
import android.util.Base64;
import android.util.Log;
import java.io.ByteArrayOutputStream;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Set;
import org.json.JSONArray;
import org.json.JSONObject;

final class Apps {
    static final Set<String> HIDDEN = Set.of("com.android.settings", "com.android.contacts", "com.android.calendar");
    private static final ComponentName SETTINGS_LAUNCHER = new ComponentName("com.android.settings", "com.android.settings.Settings");
    private static final int ICON_PX = 192;

    static void hideSettings(Context c) {
        try {
            c.getPackageManager().setComponentEnabledSetting(SETTINGS_LAUNCHER,
                    PackageManager.COMPONENT_ENABLED_STATE_DISABLED, PackageManager.DONT_KILL_APP);
        } catch (IllegalArgumentException | SecurityException e) {
            Log.w(App.TAG, "hide settings: " + e);
        }
    }

    private static List<ResolveInfo> launchable(Context c, String pkg) {
        Intent i = new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER);
        if (pkg != null) i.setPackage(pkg);
        return c.getPackageManager().queryIntentActivities(i, 0);
    }

    static JSONObject list(Context c, JSONObject p) throws Exception {
        boolean all = p.optBoolean("includeHidden", false);
        PackageManager pm = c.getPackageManager();
        List<JSONObject> apps = new ArrayList<>();
        for (ResolveInfo ri : launchable(c, null)) {
            String pkg = ri.activityInfo.packageName;
            boolean hidden = HIDDEN.contains(pkg);
            if (hidden && !all) continue;
            JSONObject a = new JSONObject();
            a.put("package", pkg);
            a.put("activity", ri.activityInfo.name);
            a.put("label", String.valueOf(ri.loadLabel(pm)));
            a.put("system", (ri.activityInfo.applicationInfo.flags & android.content.pm.ApplicationInfo.FLAG_SYSTEM) != 0);
            if (all) a.put("hidden", hidden);
            apps.add(a);
        }
        Collections.sort(apps, (x, y) -> {
            int k = x.optString("package").compareTo(y.optString("package"));
            return k != 0 ? k : x.optString("activity").compareTo(y.optString("activity"));
        });
        return new JSONObject().put("apps", new JSONArray(apps));
    }

    static JSONObject icon(Context c, JSONObject p) throws Exception {
        String pkg = p.getString("package");
        List<ResolveInfo> l = launchable(c, pkg);
        Drawable d;
        try {
            d = l.isEmpty() ? c.getPackageManager().getApplicationIcon(pkg) : l.get(0).loadIcon(c.getPackageManager());
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", "no such package");
        }
        Bitmap b = Bitmap.createBitmap(ICON_PX, ICON_PX, Bitmap.Config.ARGB_8888);
        Canvas canvas = new Canvas(b);
        d.setBounds(0, 0, ICON_PX, ICON_PX);
        d.draw(canvas);
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        b.compress(Bitmap.CompressFormat.PNG, 100, out);
        b.recycle();
        return new JSONObject().put("package", pkg).put("png", Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP));
    }
}
