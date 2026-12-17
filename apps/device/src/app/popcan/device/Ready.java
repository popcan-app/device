package app.popcan.device;

import android.os.SystemClock;
import android.os.SystemProperties;
import android.os.UserManager;
import android.util.Log;
import org.json.JSONObject;

final class Ready {
    static final long WAIT_MS = 60_000;
    private static final long POLL_MS = 25;
    private static boolean ready;
    private static volatile boolean synced;

    private Ready() {}

    static synchronized boolean get() {
        return ready;
    }

    static void synced() {
        synced = true;
    }

    static boolean gated(String method) {
        return method.startsWith("apps.") || method.startsWith("packages.") || method.startsWith("contacts.")
                || method.startsWith("calendar.") || method.startsWith("profiles.") || method.startsWith("accounts.")
                || method.startsWith("store.") || method.equals("services.configure") || method.equals("display.launch");
    }

    static void start(App app) {
        Thread t = new Thread(() -> {
            UserManager um = app.getSystemService(UserManager.class);
            while (!("1".equals(SystemProperties.get("sys.boot_completed", "")) && um.isUserUnlocked() && synced)) {
                SystemClock.sleep(POLL_MS);
            }
            mark();
        }, "popcan-ready");
        t.setDaemon(true);
        t.start();
    }

    private static synchronized void mark() {
        ready = true;
        Log.i(App.TAG, "ready");
        Server.emit("device.ready", new JSONObject());
        Ready.class.notifyAll();
    }

    static synchronized void await() throws Exception {
        long end = SystemClock.uptimeMillis() + WAIT_MS;
        for (long left = WAIT_MS; !ready && left > 0; left = end - SystemClock.uptimeMillis()) Ready.class.wait(left);
        if (!ready) throw new Server.Failure("not_ready", "the device is still booting");
    }
}
