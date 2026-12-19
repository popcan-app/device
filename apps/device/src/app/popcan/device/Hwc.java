package app.popcan.device;

import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Process;
import android.os.SystemClock;
import android.os.SystemProperties;
import java.io.IOException;
import java.nio.charset.StandardCharsets;

final class Hwc {
    private static final String SOCKET = "popcan.hwc";
    private static final long MIN_BOOST_GAP_MS = 80;
    private static final long BOOST_AGAIN_MS = 150;
    private static final long FRESH_MS = 700;
    private static volatile Handler handler;
    private static volatile long lastBoost;

    private Hwc() {}

    private static Handler handler() {
        Handler h = handler;
        if (h != null) return h;
        synchronized (Hwc.class) {
            if (handler == null) {
                HandlerThread t = new HandlerThread("popcan-hwc");
                t.setDaemon(true);
                t.start();
                handler = new Handler(t.getLooper());
            }
            return handler;
        }
    }

    static void boost() {
        long now = SystemClock.uptimeMillis();
        if (now - lastBoost < MIN_BOOST_GAP_MS) return;
        lastBoost = now;
        handler().post(() -> send("boost\n"));
    }

    static void wake() {
        if (!"1".equals(SystemProperties.get("debug.popcan.hwc.idle", ""))) return;
        long end = SystemClock.uptimeMillis() + FRESH_MS;
        do {
            lastBoost = SystemClock.uptimeMillis();
            send("boost\n");
            SystemClock.sleep(BOOST_AGAIN_MS);
        } while (SystemClock.uptimeMillis() < end);
    }

    static void streams(int count, int fps) {
        int n = Math.max(0, count);
        int f = Math.max(0, fps);
        handler().post(() -> send("streams " + n + " " + f + "\n"));
    }

    private static void send(String msg) {
        try (LocalSocket s = new LocalSocket()) {
            s.connect(new LocalSocketAddress(SOCKET, LocalSocketAddress.Namespace.ABSTRACT));
            s.setSoTimeout(500);
            int uid = s.getPeerCredentials().getUid();
            if (uid != 0 && uid != Process.SYSTEM_UID) return;
            s.getOutputStream().write(msg.getBytes(StandardCharsets.UTF_8));
            s.getOutputStream().flush();
        } catch (IOException ignored) {
        }
    }
}
