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
import java.util.function.IntSupplier;

final class Hwc {
    private static final String SOCKET = "popcan.hwc";
    private static final long MIN_BOOST_GAP_MS = 80;
    private static final long BOOST_AGAIN_MS = 150;
    private static final long FRESH_MS = 700;
    private static volatile Handler handler;
    private static volatile long lastBoost;
    private static volatile long heldUntil;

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

    // A fling or an animation that a touch began goes on after the boost of the touch has ended.
    static void hold(long ms) {
        heldUntil = SystemClock.uptimeMillis() + ms;
        handler().removeCallbacks(HOLD);
        handler().post(HOLD);
    }

    private static final Runnable HOLD = new Runnable() {
        @Override
        public void run() {
            boost();
            if (SystemClock.uptimeMillis() < heldUntil) handler().postDelayed(this, BOOST_AGAIN_MS);
        }
    };

    static boolean idle() {
        return "1".equals(SystemProperties.get("debug.popcan.hwc.idle", ""));
    }

    static void wake() {
        long end = SystemClock.uptimeMillis() + FRESH_MS;
        do {
            lastBoost = SystemClock.uptimeMillis();
            send("boost\n");
            SystemClock.sleep(BOOST_AGAIN_MS);
        } while (SystemClock.uptimeMillis() < end);
    }

    static void streams(IntSupplier count) {
        handler().post(StreamCount.notice(count, Hwc::send));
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
