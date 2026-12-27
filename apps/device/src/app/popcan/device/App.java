package app.popcan.device;

import android.app.Application;
import android.content.ComponentName;
import android.content.BroadcastReceiver;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.database.ContentObserver;
import android.net.Uri;
import android.os.HandlerThread;
import android.os.UserManager;
import android.provider.CalendarContract;
import android.provider.ContactsContract;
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
    volatile ContactsSync contacts;
    volatile CalendarSync calendar;
    private Handler work;

    @Override
    public void onCreate() {
        super.onCreate();
        instance = this;
        if (Clones.user() != 0) {
            server = new Server(this);
            ensureKeyboard();
            Browser.start(this);
            return;
        }
        applyDeviceName();
        DeviceState.start(this);
        ensureKeyboard();
        Autofill.ensure(this);
        Clones.start(this);
        biometrics = new Biometrics(this);
        server = new Server(this);
        server.start();
        biometrics.start();
        Apps.hideSettings(this);
        Notifications.start(this);
        CaCerts.approve(this);
        Camera.start();
        Microphone.start(this);
        Sensors.start();
        Nfc.start(this);
        DeviceControl.start(this);
        Ui.start(this);
        Reach.start(this);
        Browser.start(this);
        Sessions.start(this);
        Network.start(this);
        Packages.start(this);
        Store.start(this);
        Services.start(this);
        PermissionPolicy.start(this);
        Clipboard.start(this);
        ContactsVisibility.start(this);
        Ops.start(this);
        Ready.start(this);
        HandlerThread t = new HandlerThread("popcan-sync");
        t.start();
        work = new Handler(t.getLooper());
        if (getSystemService(UserManager.class).isUserUnlocked()) {
            work.post(this::startSync);
        } else {
            registerReceiver(new BroadcastReceiver() {
                @Override
                public void onReceive(Context c, Intent i) {
                    unregisterReceiver(this);
                    work.post(App.this::startSync);
                }
            }, new IntentFilter(Intent.ACTION_USER_UNLOCKED));
        }
    }

    private void startSync() {
        try {
            Accounts.ensure(this);
            ContactsSync cs = new ContactsSync(this);
            contacts = cs;
            calendar = new CalendarSync(this);
            watch(ContactsContract.AUTHORITY_URI, "contacts.changed", () -> {
                cs.ensureVisibleOnce();
                return cs.dirty();
            });
            ContactsVisibility.synced();
            watch(CalendarContract.Events.CONTENT_URI, "calendar.changed", () -> calendar.dirty());
        } catch (RuntimeException e) {
            Log.e(TAG, "sync", e);
        } finally {
            Ready.synced();
        }
    }

    void notifyCalendarChanged() {
        Handler h = work;
        if (h == null) return;
        h.post(() -> {
            CalendarSync cs = calendar;
            if (cs == null) return;
            int n = cs.dirty();
            if (n == 0) return;
            try {
                server.event("calendar.changed", new org.json.JSONObject().put("dirty", n));
            } catch (org.json.JSONException ignored) {
            }
        });
    }

    private void watch(Uri uri, String event, java.util.function.IntSupplier dirty) {
        Runnable check = () -> {
            int n;
            try {
                n = dirty.getAsInt();
            } catch (RuntimeException e) {
                Log.w(TAG, event + ": " + e);
                return;
            }
            if (n == 0) return;
            try {
                server.event(event, new org.json.JSONObject().put("dirty", n));
            } catch (org.json.JSONException ignored) {
            }
        };
        getContentResolver().registerContentObserver(uri, true, new ContentObserver(work) {
            @Override
            public void onChange(boolean self) {
                work.removeCallbacks(check);
                work.postDelayed(check, 1000);
            }
        });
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
