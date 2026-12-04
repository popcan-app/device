package app.popcan.device;

import android.app.Application;
import android.content.ComponentName;
import android.content.ContentResolver;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemProperties;
import android.provider.Settings;
import android.util.Log;

public class App extends Application {
    static final String TAG = "Popcan";
    static App instance;
    final Handler main = new Handler(Looper.getMainLooper());
    Server server;
    Biometrics biometrics;

    @Override
    public void onCreate() {
        super.onCreate();
        instance = this;
        applyDeviceName();
        ensureKeyboard();
        biometrics = new Biometrics(this);
        server = new Server(this);
        server.start();
        biometrics.start();
    }

    private void ensureKeyboard() {
        ContentResolver cr = getContentResolver();
        String current = Settings.Secure.getString(cr, Settings.Secure.DEFAULT_INPUT_METHOD);
        if (current != null && !current.isEmpty()) return;
        String me = new ComponentName(this, Keyboard.class).flattenToShortString();
        String enabled = Settings.Secure.getString(cr, Settings.Secure.ENABLED_INPUT_METHODS);
        if (enabled == null || enabled.isEmpty()) {
            enabled = me;
        } else if (!(":" + enabled + ":").contains(":" + me + ":")) {
            enabled = enabled + ":" + me;
        }
        try {
            Settings.Secure.putString(cr, Settings.Secure.ENABLED_INPUT_METHODS, enabled);
            Settings.Secure.putString(cr, Settings.Secure.DEFAULT_INPUT_METHOD, me);
        } catch (SecurityException e) {
            Log.w(TAG, "keyboard: " + e);
        }
    }

    private void applyDeviceName() {
        String name = SystemProperties.get("ro.popcan.device_name", "");
        if (name.isEmpty()) return;
        try {
            Settings.Global.putString(getContentResolver(), Settings.Global.DEVICE_NAME, name);
            Settings.Secure.putString(getContentResolver(), "bluetooth_name", name);
        } catch (SecurityException e) {
            Log.w(TAG, "device name: " + e);
        }
    }
}
