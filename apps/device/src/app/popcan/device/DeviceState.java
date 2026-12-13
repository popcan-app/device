package app.popcan.device;

import android.content.BroadcastReceiver;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.database.ContentObserver;
import android.media.AudioManager;
import android.os.BatteryManager;
import android.os.Handler;
import android.os.HandlerThread;
import android.provider.Settings;
import android.util.Log;

final class DeviceState {
    private static final int STAY_ON = BatteryManager.BATTERY_PLUGGED_AC | BatteryManager.BATTERY_PLUGGED_USB
            | BatteryManager.BATTERY_PLUGGED_WIRELESS;
    private static final int[] STREAMS = {
        AudioManager.STREAM_VOICE_CALL, AudioManager.STREAM_SYSTEM, AudioManager.STREAM_RING, AudioManager.STREAM_MUSIC,
        AudioManager.STREAM_ALARM, AudioManager.STREAM_NOTIFICATION, AudioManager.STREAM_DTMF,
        AudioManager.STREAM_ACCESSIBILITY,
    };

    private DeviceState() {}

    static void start(Context c) {
        HandlerThread t = new HandlerThread("popcan-state");
        t.start();
        Handler h = new Handler(t.getLooper());
        Runnable screen = () -> screen(c);
        Runnable volume = () -> volume(c);
        h.post(screen);
        h.post(() -> runtimeTuning(c));
        h.post(() -> keyguard(c));
        h.post(volume);
        ContentResolver cr = c.getContentResolver();
        ContentObserver o = new ContentObserver(h) {
            @Override
            public void onChange(boolean self) {
                h.removeCallbacks(screen);
                h.postDelayed(screen, 200);
            }
        };
        cr.registerContentObserver(Settings.System.getUriFor(Settings.System.SCREEN_OFF_TIMEOUT), false, o);
        cr.registerContentObserver(Settings.Global.getUriFor(Settings.Global.STAY_ON_WHILE_PLUGGED_IN), false, o);
        cr.registerContentObserver(Settings.Secure.getUriFor("screensaver_enabled"), false, o);
        IntentFilter f = new IntentFilter();
        f.addAction("android.media.VOLUME_CHANGED_ACTION");
        f.addAction("android.media.STREAM_MUTE_CHANGED_ACTION");
        f.addAction(AudioManager.RINGER_MODE_CHANGED_ACTION);
        c.registerReceiver(new BroadcastReceiver() {
            @Override
            public void onReceive(Context ctx, Intent i) {
                h.removeCallbacks(volume);
                h.postDelayed(volume, 100);
            }
        }, f, null, h, Context.RECEIVER_NOT_EXPORTED);
    }

    private static void screen(Context c) {
        ContentResolver cr = c.getContentResolver();
        try {
            if (Settings.System.getInt(cr, Settings.System.SCREEN_OFF_TIMEOUT, 0) != Integer.MAX_VALUE) {
                Settings.System.putInt(cr, Settings.System.SCREEN_OFF_TIMEOUT, Integer.MAX_VALUE);
            }
            if (Settings.Global.getInt(cr, Settings.Global.STAY_ON_WHILE_PLUGGED_IN, 0) != STAY_ON) {
                Settings.Global.putInt(cr, Settings.Global.STAY_ON_WHILE_PLUGGED_IN, STAY_ON);
            }
            if (Settings.Secure.getInt(cr, "screensaver_enabled", 1) != 0) {
                Settings.Secure.putInt(cr, "screensaver_enabled", 0);
            }
        } catch (RuntimeException e) {
            Log.w(App.TAG, "screen: " + e);
        }
    }

    private static void runtimeTuning(Context c) {
        ContentResolver cr = c.getContentResolver();
        try {
            Settings.System.putInt(cr, "multi_audio_focus_enabled", 1);
            Settings.Global.putString(cr, "cached_apps_freezer", "enabled");
        } catch (RuntimeException e) {
            Log.w(App.TAG, "tuning settings: " + e);
        }
        try {
            Class<?> dc = Class.forName("android.provider.DeviceConfig");
            java.lang.reflect.Method set = dc.getMethod("setProperty", String.class, String.class, String.class, boolean.class);
            set.invoke(null, "activity_manager", "max_phantom_processes", "256", false);
            set.invoke(null, "activity_manager", "freezer_debounce_timeout", "1000", false);
            set.invoke(null, "app_hibernation", "app_hibernation_enabled", "false", false);
        } catch (ReflectiveOperationException | RuntimeException e) {
            Log.w(App.TAG, "device_config: " + e);
        }
    }

    private static void keyguard(Context c) {
        try {
            Class<?> k = Class.forName("com.android.internal.widget.LockPatternUtils");
            Object u = k.getConstructor(Context.class).newInstance(c);
            int user = android.os.Process.myUid() / 100000;
            if (!(boolean) k.getMethod("isLockScreenDisabled", int.class).invoke(u, user)) {
                k.getMethod("setLockScreenDisabled", boolean.class, int.class).invoke(u, true, user);
            }
        } catch (ReflectiveOperationException | RuntimeException e) {
            Log.w(App.TAG, "keyguard: " + (e.getCause() != null ? e.getCause() : e));
        }
    }

    private static void volume(Context c) {
        AudioManager am = c.getSystemService(AudioManager.class);
        try {
            if (am.getRingerMode() != AudioManager.RINGER_MODE_NORMAL) am.setRingerMode(AudioManager.RINGER_MODE_NORMAL);
        } catch (RuntimeException e) {
            Log.w(App.TAG, "ringer: " + e);
        }
        for (int s : STREAMS) {
            try {
                if (am.isStreamMute(s)) am.adjustStreamVolume(s, AudioManager.ADJUST_UNMUTE, 0);
                int max = am.getStreamMaxVolume(s);
                if (am.getStreamVolume(s) != max) am.setStreamVolume(s, max, 0);
            } catch (RuntimeException e) {
                Log.w(App.TAG, "volume " + s + ": " + e);
            }
        }
    }
}
