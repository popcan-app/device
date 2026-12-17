package app.popcan.device;

import android.app.AlarmManager;
import android.app.UiModeManager;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.location.Location;
import android.location.LocationManager;
import android.location.provider.ProviderProperties;
import android.net.ConnectivityManager;
import android.net.NetworkCapabilities;
import android.net.wifi.WifiManager;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.IBinder;
import android.os.LocaleList;
import android.os.ParcelFileDescriptor;
import android.os.PowerManager;
import android.os.Process;
import android.os.ResultReceiver;
import android.os.SystemClock;
import android.os.UserHandle;
import android.provider.DeviceConfig;
import android.provider.Settings;
import android.util.Log;
import java.io.File;
import java.io.FileDescriptor;
import java.io.FileInputStream;
import java.net.NetworkInterface;
import java.nio.charset.StandardCharsets;
import java.util.Locale;
import java.util.Map;
import java.util.TimeZone;
import java.util.TreeMap;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import org.json.JSONObject;

final class DeviceControl {
    private static final String[] PROVIDERS = {LocationManager.GPS_PROVIDER, LocationManager.NETWORK_PROVIDER, LocationManager.FUSED_PROVIDER};
    private static final String THEME = "theme_customization_overlay_packages";
    private static final String[] STYLES = {"TONAL_SPOT", "VIBRANT", "EXPRESSIVE", "SPRITZ", "RAINBOW", "FRUIT_SALAD", "CONTENT", "MONOCHROMATIC", "NEUTRAL"};

    private static Handler handler;
    private static JSONObject location;
    private static final Map<Integer, JSONObject> uidLocations = new TreeMap<>();
    private static JSONObject battery = new JSONObject();
    private static final Runnable repeat = DeviceControl::repeatLocation;

    private DeviceControl() {}

    static void start(Context c) {
        HandlerThread t = new HandlerThread("popcan-control");
        t.start();
        handler = new Handler(t.getLooper());
    }

    static JSONObject state(Context c) throws Exception {
        ContentResolver cr = c.getContentResolver();
        JSONObject s = new JSONObject();
        synchronized (DeviceControl.class) {
            s.put("location", location == null ? JSONObject.NULL : new JSONObject(location.toString()));
            s.put("battery", new JSONObject(battery.toString()));
        }
        boolean auto = Settings.System.getInt(cr, Settings.System.ACCELEROMETER_ROTATION, 0) == 1;
        s.put("rotation", auto ? "auto" : Settings.System.getInt(cr, Settings.System.USER_ROTATION, 0));
        s.put("locales", c.getResources().getConfiguration().getLocales().toLanguageTags());
        s.put("timezone", TimeZone.getDefault().getID());
        s.put("hour24", "24".equals(Settings.System.getString(cr, Settings.System.TIME_12_24)));
        s.put("dark", c.getSystemService(UiModeManager.class).getNightMode() == UiModeManager.MODE_NIGHT_YES);
        String theme = Settings.Secure.getString(cr, THEME);
        JSONObject t = theme == null || theme.isEmpty() ? new JSONObject() : new JSONObject(theme);
        s.put("accent", t.has("android.theme.customization.system_palette") ? "#" + t.optString("android.theme.customization.system_palette") : JSONObject.NULL);
        s.put("style", t.optString("android.theme.customization.theme_style", "TONAL_SPOT"));
        s.put("airplane", Settings.Global.getInt(cr, Settings.Global.AIRPLANE_MODE_ON, 0) == 1);
        s.put("wifi", hasWifiTransport(c) || c.getSystemService(WifiManager.class).isWifiEnabled());
        s.put("animations", animations(cr));
        s.put("sim", simState(c));
        s.put("gcm", gcmState(c));
        s.put("ready", Ready.get());
        return s;
    }

    private static final String SETTING_GCM_MODE = "popcan_gcm_mode";
    private static final String SETTING_GCM_CHOICE = "popcan_gcm_choice";

    private static String gcmChoice(Context c) {
        String choice = Settings.Global.getString(c.getContentResolver(), SETTING_GCM_CHOICE);
        return choice == null ? gcmMode(c) : choice;
    }

    static void applyGcm(Context c, boolean microg) throws Exception {
        ContentResolver cr = c.getContentResolver();
        String choice = gcmChoice(c), mode = microg ? choice : "off";
        if (Settings.Global.getString(cr, SETTING_GCM_CHOICE) == null) Settings.Global.putString(cr, SETTING_GCM_CHOICE, choice);
        if (mode.equals(Settings.Global.getString(cr, SETTING_GCM_MODE))) return;
        Settings.Global.putString(cr, SETTING_GCM_MODE, mode);
        Profiles.onGcmModeChanged(c, mode);
    }

    static String gcmMode(Context c) {
        String mode = Settings.Global.getString(c.getContentResolver(), SETTING_GCM_MODE);
        if ("synthetic".equals(mode) || "off".equals(mode)) return mode;
        return "real";
    }

    static JSONObject gcmState(Context c) throws Exception {
        return new JSONObject().put("mode", gcmChoice(c));
    }

    static JSONObject setGcm(Context c, JSONObject p) throws Exception {
        Object raw = p.opt("mode");
        if (!(raw instanceof String)) {
            throw new Server.Failure("bad_params", "mode must be real, synthetic, or off");
        }
        String mode = (String) raw;
        if (!"real".equals(mode) && !"synthetic".equals(mode) && !"off".equals(mode)) {
            throw new Server.Failure("bad_params", "mode must be real, synthetic, or off");
        }
        synchronized (Profiles.class) {
            Settings.Global.putString(c.getContentResolver(), SETTING_GCM_CHOICE, mode);
            applyGcm(c, !Services.available() || Services.microg());
        }
        return gcmState(c);
    }

    private static final String[][] ANIMATIONS = {
        {"window", Settings.Global.WINDOW_ANIMATION_SCALE},
        {"transition", Settings.Global.TRANSITION_ANIMATION_SCALE},
        {"animator", Settings.Global.ANIMATOR_DURATION_SCALE},
    };

    private static JSONObject animations(ContentResolver cr) throws Exception {
        JSONObject a = new JSONObject();
        for (String[] k : ANIMATIONS) a.put(k[0], (double) Settings.Global.getFloat(cr, k[1], 1f));
        return a;
    }

    static JSONObject setAnimations(Context c, JSONObject p) throws Exception {
        ContentResolver cr = c.getContentResolver();
        float[] v = new float[ANIMATIONS.length];
        for (int i = 0; i < ANIMATIONS.length; i++) {
            String key = ANIMATIONS[i][0];
            v[i] = Float.NaN;
            if (p.has("all")) v[i] = (float) p.optDouble("all", Double.NaN);
            if (p.has(key)) v[i] = (float) p.optDouble(key, Double.NaN);
            if (!p.has("all") && !p.has(key)) continue;
            if (!(v[i] >= 0 && v[i] <= 10)) throw new Server.Failure("bad_params", key + " must be 0 to 10");
        }
        for (int i = 0; i < ANIMATIONS.length; i++) {
            if (!Float.isNaN(v[i])) Settings.Global.putFloat(cr, ANIMATIONS[i][1], v[i]);
        }
        return animations(cr);
    }

    static JSONObject setLocation(Context c, JSONObject p) throws Exception {
        double lat = p.optDouble("latitude", Double.NaN), lon = p.optDouble("longitude", Double.NaN);
        if (!(lat >= -90 && lat <= 90) || !(lon >= -180 && lon <= 180)) {
            throw new Server.Failure("bad_params", "latitude -90 to 90 and longitude -180 to 180");
        }
        JSONObject l = new JSONObject().put("latitude", lat).put("longitude", lon).put("accuracy", p.optDouble("accuracy", 5));
        for (String k : new String[] {"altitude", "speed", "bearing"}) if (p.has(k)) l.put(k, p.getDouble(k));
        if (p.has("package") || p.has("uid")) {
            int uid = locationUid(c, p);
            allowMockForUser(c, uid / 100000);
            synchronized (DeviceControl.class) {
                uidLocations.put(uid, l);
                syncUidLocations();
            }
            return new JSONObject(l.toString()).put("uid", uid);
        }
        LocationManager lm = c.getSystemService(LocationManager.class);
        synchronized (DeviceControl.class) {
            if (location == null) {
                allowMock(c);
                for (String name : PROVIDERS) {
                    try {
                        lm.removeTestProvider(name);
                    } catch (IllegalArgumentException ignored) {
                    }
                    lm.addTestProvider(name, new ProviderProperties.Builder().setAccuracy(ProviderProperties.ACCURACY_FINE)
                            .setPowerUsage(ProviderProperties.POWER_USAGE_LOW).build());
                    lm.setTestProviderEnabled(name, true);
                }
            }
            location = l;
            push(lm);
        }
        handler.removeCallbacks(repeat);
        handler.postDelayed(repeat, 1000);
        return l;
    }

    static JSONObject clearLocation(Context c, JSONObject p) throws Exception {
        if (p.has("package") || p.has("uid")) {
            int uid = locationUid(c, p);
            synchronized (DeviceControl.class) {
                uidLocations.remove(uid);
                syncUidLocations();
            }
            return new JSONObject();
        }
        handler.removeCallbacks(repeat);
        LocationManager lm = c.getSystemService(LocationManager.class);
        synchronized (DeviceControl.class) {
            location = null;
            uidLocations.clear();
            syncUidLocations();
            for (String name : PROVIDERS) {
                try {
                    lm.removeTestProvider(name);
                } catch (IllegalArgumentException ignored) {
                }
            }
        }
        return new JSONObject();
    }

    private static int locationUid(Context c, JSONObject p) throws Exception {
        int user = Apps.user(p);
        if (p.has("package")) {
            String pkg = Limits.id(p, "package");
            Profiles.require(c, user);
            try {
                int uid = Apps.packageUid(c, pkg, user);
                if (p.has("uid") && p.optInt("uid", -1) != uid) throw new Server.Failure("bad_params", pkg + " has uid " + uid);
                return uid;
            } catch (PackageManager.NameNotFoundException e) {
                throw new Server.Failure("not_found", pkg + " is not installed");
            }
        }
        int uid = p.optInt("uid", -1);
        if (!Network.isAppUid(uid)) throw new Server.Failure("bad_params", "uid " + uid + " is not an app uid");
        return uid;
    }

    private static void syncUidLocations() {
        StringBuilder sb = new StringBuilder();
        for (Map.Entry<Integer, JSONObject> e : uidLocations.entrySet()) {
            JSONObject l = e.getValue();
            if (sb.length() > 0) sb.append('\n');
            sb.append(String.format(Locale.ROOT, "%d %.8f %.8f %.4f %s %s %s",
                    e.getKey(),
                    l.optDouble("latitude"),
                    l.optDouble("longitude"),
                    l.optDouble("accuracy", 5),
                    l.has("altitude") ? Double.toString(l.optDouble("altitude")) : "NaN",
                    l.has("speed") ? Double.toString(l.optDouble("speed")) : "NaN",
                    l.has("bearing") ? Double.toString(l.optDouble("bearing")) : "NaN"));
        }
        try {
            DeviceConfig.setProperty("popcan", "locations", sb.toString(), false);
        } catch (Throwable t) {
            Log.w(App.TAG, "uid locations config: " + t);
        }
    }

    private static void allowMockForUser(Context c, int user) throws Exception {
        allowMock(c);
        if (user > 0) {
            LocationManager lm = c.getSystemService(LocationManager.class);
            LocationManager.class.getMethod("setLocationEnabledForUser", boolean.class, UserHandle.class)
                    .invoke(lm, true, Profiles.of(user));
        }
    }

    private static void repeatLocation() {
        App a = App.instance;
        if (a == null) return;
        synchronized (DeviceControl.class) {
            if (location == null) return;
            try {
                push(a.getSystemService(LocationManager.class));
            } catch (Exception e) {
                Log.w(App.TAG, "location: " + e);
            }
        }
        handler.postDelayed(repeat, 1000);
    }

    private static void push(LocationManager lm) throws Exception {
        for (String name : PROVIDERS) {
            Location l = new Location(name);
            l.setLatitude(location.getDouble("latitude"));
            l.setLongitude(location.getDouble("longitude"));
            l.setAccuracy((float) location.getDouble("accuracy"));
            if (location.has("altitude")) l.setAltitude(location.getDouble("altitude"));
            if (location.has("speed")) l.setSpeed((float) location.getDouble("speed"));
            if (location.has("bearing")) l.setBearing((float) location.getDouble("bearing"));
            l.setTime(System.currentTimeMillis());
            l.setElapsedRealtimeNanos(SystemClock.elapsedRealtimeNanos());
            lm.setTestProviderLocation(name, l);
        }
    }

    private static void allowMock(Context c) throws Exception {
        Object ops = c.getSystemService(Context.APP_OPS_SERVICE);
        ops.getClass().getMethod("setMode", String.class, int.class, String.class, int.class)
                .invoke(ops, "android:mock_location", Process.myUid(), c.getPackageName(), 0);
        LocationManager lm = c.getSystemService(LocationManager.class);
        if (!lm.isLocationEnabled()) {
            LocationManager.class.getMethod("setLocationEnabledForUser", boolean.class, UserHandle.class)
                    .invoke(lm, true, Process.myUserHandle());
        }
    }

    static JSONObject setRotation(Context c, JSONObject p) throws Exception {
        ContentResolver cr = c.getContentResolver();
        Object r = p.opt("rotation");
        if ("auto".equals(r)) {
            Settings.System.putInt(cr, Settings.System.ACCELEROMETER_ROTATION, 1);
        } else if (r instanceof Number && ((Number) r).intValue() >= 0 && ((Number) r).intValue() <= 3) {
            Settings.System.putInt(cr, Settings.System.ACCELEROMETER_ROTATION, 0);
            Settings.System.putInt(cr, Settings.System.USER_ROTATION, ((Number) r).intValue());
        } else {
            throw new Server.Failure("bad_params", "rotation: 0, 1, 2, 3 (quarter turns) or \"auto\"");
        }
        return new JSONObject();
    }

    static JSONObject setBattery(Context c, JSONObject p) throws Exception {
        if (p.has("level")) {
            int level = p.getInt("level");
            if (level < 0 || level > 100) throw new Server.Failure("bad_params", "level 0 to 100");
            shell("battery", "set", "level", String.valueOf(level));
        }
        if (p.has("plugged")) {
            String plugged = p.getString("plugged");
            switch (plugged) {
                case "none":
                    shell("battery", "unplug");
                    break;
                case "ac":
                case "usb":
                case "wireless":
                    for (String k : new String[] {"ac", "usb", "wireless"}) shell("battery", "set", k, k.equals(plugged) ? "1" : "0");
                    break;
                default:
                    throw new Server.Failure("bad_params", "plugged: none, ac, usb or wireless");
            }
        }
        if (p.has("charging") || p.has("plugged")) {
            boolean charging = p.has("charging") ? p.getBoolean("charging") : !"none".equals(p.getString("plugged"));
            shell("battery", "set", "status", charging ? "2" : "3");
        }
        if (p.has("powerSave")) {
            PowerManager pm = c.getSystemService(PowerManager.class);
            boolean ok = (boolean) PowerManager.class.getMethod("setPowerSaveModeEnabled", boolean.class).invoke(pm, p.getBoolean("powerSave"));
            if (!ok) throw new Server.Failure("rejected", "battery saver refused the change (it stays off while plugged in)");
        }
        synchronized (DeviceControl.class) {
            for (String k : new String[] {"level", "plugged", "charging", "powerSave"}) if (p.has(k)) battery.put(k, p.get(k));
        }
        return new JSONObject();
    }

    static JSONObject resetBattery(Context c) throws Exception {
        shell("battery", "reset");
        PowerManager.class.getMethod("setPowerSaveModeEnabled", boolean.class).invoke(c.getSystemService(PowerManager.class), false);
        synchronized (DeviceControl.class) {
            battery = new JSONObject();
        }
        return new JSONObject();
    }

    static JSONObject setLocale(Context c, JSONObject p) throws Exception {
        String tags = Limits.text(p, "locales");
        LocaleList l = LocaleList.forLanguageTags(tags);
        if (l.isEmpty() || l.get(0).getLanguage().isEmpty()) throw new Server.Failure("bad_params", "locales: BCP 47 tags, comma-separated");
        Class.forName("com.android.internal.app.LocalePicker").getMethod("updateLocales", LocaleList.class).invoke(null, l);
        notifySimChanged(c);
        return new JSONObject().put("locales", l.toLanguageTags());
    }

    static JSONObject setTime(Context c, JSONObject p) throws Exception {
        ContentResolver cr = c.getContentResolver();
        boolean tzChanged = false;
        if (p.has("timezone")) {
            String id = Limits.text(p, "timezone");
            if (!java.util.Arrays.asList(TimeZone.getAvailableIDs()).contains(id)) throw new Server.Failure("bad_params", "unknown time zone " + id);
            Settings.Global.putInt(cr, Settings.Global.AUTO_TIME_ZONE, 0);
            c.getSystemService(AlarmManager.class).setTimeZone(id);
            tzChanged = true;
        }
        if (p.has("hour24")) {
            Settings.System.putString(cr, Settings.System.TIME_12_24, p.getBoolean("hour24") ? "24" : "12");
        }
        if (tzChanged) notifySimChanged(c);
        return new JSONObject();
    }

    private static final String SETTING_SIM = "popcan_sim";
    private static final String ACTION_SIM_CHANGED = "app.popcan.device.SIM_CHANGED";

    private static String sysProp(String key) {
        try {
            return (String) Class.forName("android.os.SystemProperties")
                    .getMethod("get", String.class, String.class)
                    .invoke(null, key, "");
        } catch (Throwable ignored) {
            return "";
        }
    }

    private static Map<String, String> parseSimConfig(String raw) {
        Map<String, String> out = new TreeMap<>();
        if (raw == null || raw.isEmpty()) return out;
        for (String line : raw.split("\n")) {
            int eq = line.indexOf('=');
            if (eq <= 0) continue;
            String k = line.substring(0, eq).trim();
            String v = line.substring(eq + 1).trim();
            if (!k.isEmpty() && !v.isEmpty()) out.put(k, v);
        }
        return out;
    }

    private static JSONObject simState(Context c) throws Exception {
        Map<String, String> cfg = parseSimConfig(Settings.Global.getString(c.getContentResolver(), SETTING_SIM));
        String state = sysProp("gsm.sim.state");
        boolean absent = "ABSENT".equals(state) || "1".equals(cfg.get("absent"));
        JSONObject out = new JSONObject().put("absent", absent).put("override", !cfg.isEmpty());
        if (!absent) {
            String iso = sysProp("gsm.sim.operator.iso-country");
            if (iso.isEmpty()) iso = cfg.getOrDefault("country", "");
            String num = sysProp("gsm.sim.operator.numeric");
            String op = sysProp("gsm.sim.operator.alpha");
            if (op.isEmpty()) op = cfg.getOrDefault("operator", "");
            String mcc = cfg.getOrDefault("mcc", num.length() >= 3 ? num.substring(0, 3) : "");
            String mnc = cfg.getOrDefault("mnc", num.length() > 3 ? num.substring(3) : "");
            if (!iso.isEmpty()) out.put("country", iso);
            if (!mcc.isEmpty()) out.put("mcc", mcc);
            if (!mnc.isEmpty()) out.put("mnc", mnc);
            if (!op.isEmpty()) out.put("operator", op);
            String phone = cfg.getOrDefault("phoneNumber", "");
            if (!phone.isEmpty()) out.put("phoneNumber", phone);
        }
        return out;
    }

    static JSONObject setSim(Context c, JSONObject p) throws Exception {
        ContentResolver cr = c.getContentResolver();
        boolean reset = p.optBoolean("reset", false);
        Map<String, String> cfg = reset ? new TreeMap<>() : parseSimConfig(Settings.Global.getString(cr, SETTING_SIM));
        if (p.has("absent")) {
            if (!(p.opt("absent") instanceof Boolean)) throw new Server.Failure("bad_params", "absent must be a boolean");
            if (p.getBoolean("absent")) cfg.put("absent", "1");
            else cfg.remove("absent");
        }
        for (String sk : new String[] {"country", "mcc", "mnc", "operator", "phoneNumber"}) {
            if (p.has(sk) && !p.isNull(sk) && !(p.opt(sk) instanceof String)) {
                throw new Server.Failure("bad_params", sk + " must be a string");
            }
        }
        if (p.has("country")) {
            if (p.isNull("country") || p.getString("country").isEmpty()) {
                cfg.remove("country");
            } else {
                String iso = p.getString("country").trim();
                if (!iso.matches("[A-Za-z]{2}")) throw new Server.Failure("bad_params", "country must be a 2-letter ISO code");
                cfg.put("country", iso.toLowerCase(Locale.ROOT));
            }
        }
        if (p.has("mcc")) {
            if (p.isNull("mcc") || p.getString("mcc").isEmpty()) {
                cfg.remove("mcc");
            } else {
                String mcc = p.getString("mcc").trim();
                if (!mcc.matches("[0-9]{3}")) throw new Server.Failure("bad_params", "mcc must be 3 digits");
                cfg.put("mcc", mcc);
            }
        }
        if (p.has("mnc")) {
            if (p.isNull("mnc") || p.getString("mnc").isEmpty()) {
                cfg.remove("mnc");
            } else {
                String mnc = p.getString("mnc").trim();
                if (!mnc.matches("[0-9]{2,3}")) throw new Server.Failure("bad_params", "mnc must be 2 or 3 digits");
                cfg.put("mnc", mnc);
            }
        }
        if (p.has("operator")) {
            if (p.isNull("operator") || p.getString("operator").trim().isEmpty()) {
                cfg.remove("operator");
            } else {
                String op = Limits.text(p, "operator").trim();
                if (op.length() > 64 || op.indexOf('\n') >= 0 || op.indexOf('\r') >= 0) {
                    throw new Server.Failure("bad_params", "operator must be 1 to 64 single-line characters");
                }
                cfg.put("operator", op);
            }
        }
        if (p.has("phoneNumber")) {
            if (p.isNull("phoneNumber") || p.getString("phoneNumber").isEmpty()) {
                cfg.remove("phoneNumber");
            } else {
                String num = p.getString("phoneNumber").trim();
                if (!num.matches("\\+?[0-9]{1,15}")) throw new Server.Failure("bad_params", "phoneNumber must be E.164 digits");
                cfg.put("phoneNumber", num);
            }
        }
        StringBuilder sb = new StringBuilder();
        for (Map.Entry<String, String> e : cfg.entrySet()) {
            sb.append(e.getKey()).append('=').append(e.getValue()).append('\n');
        }
        Settings.Global.putString(cr, SETTING_SIM, sb.toString());
        notifySimChanged(c);
        return simState(c);
    }

    private static void notifySimChanged(Context c) {
        String prevSeq = sysProp("sys.popcan.sim.seq");
        c.sendBroadcast(new Intent(ACTION_SIM_CHANGED).addFlags(Intent.FLAG_RECEIVER_REGISTERED_ONLY));
        long deadline = SystemClock.uptimeMillis() + 300;
        while (SystemClock.uptimeMillis() < deadline && prevSeq.equals(sysProp("sys.popcan.sim.seq"))) {
            SystemClock.sleep(10);
        }
    }

    static JSONObject setTheme(Context c, JSONObject p) throws Exception {
        if (p.has("dark")) {
            c.getSystemService(UiModeManager.class).setNightMode(p.getBoolean("dark") ? UiModeManager.MODE_NIGHT_YES : UiModeManager.MODE_NIGHT_NO);
        }
        if (p.has("accent") || p.has("style")) {
            ContentResolver cr = c.getContentResolver();
            String old = Settings.Secure.getString(cr, THEME);
            JSONObject t = old == null || old.isEmpty() ? new JSONObject() : new JSONObject(old);
            if (p.has("accent")) {
                if (p.isNull("accent")) {
                    t.remove("android.theme.customization.system_palette");
                    t.remove("android.theme.customization.accent_color");
                    t.put("android.theme.customization.color_source", "home_wallpaper");
                } else {
                    String a = p.getString("accent");
                    if (!a.matches("#[0-9A-Fa-f]{6}")) throw new Server.Failure("bad_params", "accent: #RRGGBB or null");
                    t.put("android.theme.customization.system_palette", a.substring(1).toUpperCase());
                    t.put("android.theme.customization.accent_color", a.substring(1).toUpperCase());
                    t.put("android.theme.customization.color_source", "preset");
                }
            }
            if (p.has("style")) {
                String s = p.getString("style");
                if (!java.util.Arrays.asList(STYLES).contains(s)) throw new Server.Failure("bad_params", "style: " + String.join(", ", STYLES));
                t.put("android.theme.customization.theme_style", s);
            }
            t.put("_applied_timestamp", System.currentTimeMillis());
            Settings.Secure.putString(cr, THEME, t.toString());
        }
        return new JSONObject();
    }

    static JSONObject setNetwork(Context c, JSONObject p) throws Exception {
        if (p.has("airplane")) {
            ConnectivityManager cm = c.getSystemService(ConnectivityManager.class);
            ConnectivityManager.class.getMethod("setAirplaneMode", boolean.class).invoke(cm, p.getBoolean("airplane"));
        }
        if (p.has("wifi")) {
            boolean on = p.getBoolean("wifi");
            if (hasUplink()) {
                Object em = c.getSystemService("ethernet");
                if (em != null) {
                    em.getClass().getMethod("setEthernetEnabled", boolean.class).invoke(em, on);
                    return new JSONObject();
                }
            }
            WifiManager wm = c.getSystemService(WifiManager.class);
            if (!wm.setWifiEnabled(on)) throw new Server.Failure("rejected", "Wi-Fi refused the change");
            if (on) handler.post(() -> join(wm, 20));
        }
        return new JSONObject();
    }

    private static boolean hasUplink() {
        try {
            return NetworkInterface.getByName("uplink0") != null;
        } catch (Exception e) {
            return false;
        }
    }

    private static boolean hasWifiTransport(Context c) {
        ConnectivityManager cm = c.getSystemService(ConnectivityManager.class);
        if (cm == null) return false;
        for (android.net.Network n : cm.getAllNetworks()) {
            NetworkCapabilities nc = cm.getNetworkCapabilities(n);
            if (nc != null && nc.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) return true;
        }
        return false;
    }

    @SuppressWarnings("deprecation")
    private static void join(WifiManager wm, int tries) {
        if (wm.getConnectionInfo() != null && wm.getConnectionInfo().getNetworkId() >= 0) return;
        if (!wm.isWifiEnabled()) {
            if (tries > 0) handler.postDelayed(() -> join(wm, tries - 1), 500);
            return;
        }
        try {
            for (android.net.wifi.WifiConfiguration n : wm.getConfiguredNetworks()) {
                Class<?> listener = Class.forName("android.net.wifi.WifiManager$ActionListener");
                WifiManager.class.getMethod("connect", int.class, listener).invoke(wm, n.networkId, null);
                return;
            }
        } catch (Exception e) {
            Log.w(App.TAG, "wifi join: " + e);
        }
    }

    static String shell(String service, String... args) throws Exception {
        IBinder b = (IBinder) Class.forName("android.os.ServiceManager").getMethod("getService", String.class).invoke(null, service);
        if (b == null) throw new Server.Failure("unavailable", "no " + service + " service");
        ParcelFileDescriptor[] pipe = ParcelFileDescriptor.createPipe();
        ParcelFileDescriptor in = ParcelFileDescriptor.open(new File("/dev/null"), ParcelFileDescriptor.MODE_READ_ONLY);
        CountDownLatch done = new CountDownLatch(1);
        int[] code = {-1};
        ResultReceiver rr = new ResultReceiver(null) {
            @Override
            protected void onReceiveResult(int result, android.os.Bundle data) {
                code[0] = result;
                done.countDown();
            }
        };
        try {
            IBinder.class.getMethod("shellCommand", FileDescriptor.class, FileDescriptor.class, FileDescriptor.class, String[].class,
                    Class.forName("android.os.ShellCallback"), ResultReceiver.class)
                    .invoke(b, in.getFileDescriptor(), pipe[1].getFileDescriptor(), pipe[1].getFileDescriptor(), args, null, rr);
        } finally {
            pipe[1].close();
            in.close();
        }
        String out;
        try (FileInputStream f = new FileInputStream(pipe[0].getFileDescriptor())) {
            out = new String(f.readAllBytes(), StandardCharsets.UTF_8).trim();
        } finally {
            pipe[0].close();
        }
        done.await(5, TimeUnit.SECONDS);
        if (code[0] != 0) throw new Server.Failure("rejected", service + " " + String.join(" ", args) + ": " + out);
        return out;
    }
}
