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
import java.util.HashMap;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.function.Supplier;
import java.util.stream.IntStream;

final class Hwc {
    private static final String SOCKET = "popcan.hwc";
    private static final long MIN_BOOST_GAP_MS = 80;
    private static final long BOOST_AGAIN_MS = 150;
    private static final long FRESH_MS = 700;
    private static final int KNOWN = 64;
    private static final Map<Integer, Long> boosted = new ConcurrentHashMap<>();
    private static final Map<Integer, Long> held = new HashMap<>();
    private static volatile Handler handler;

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

    /** A display of -1 stands for every display. */
    static void boost(int display) {
        long now = SystemClock.uptimeMillis();
        Long last = boosted.get(display);
        if (last != null && now - last < MIN_BOOST_GAP_MS) return;
        if (boosted.size() >= KNOWN) boosted.values().removeIf(t -> now - t >= MIN_BOOST_GAP_MS);
        boosted.put(display, now);
        handler().post(() -> send(ActiveDisplays.boost(display)));
    }

    // A fling or an animation that a touch began goes on after the boost of the touch has ended.
    static void hold(int display, long ms) {
        long until = SystemClock.uptimeMillis() + ms;
        handler().post(() -> {
            if (held.merge(display, until, Math::max) == until) beat(display, until);
        });
    }

    private static void beat(int display, long until) {
        if (!Long.valueOf(until).equals(held.get(display))) return;
        boost(display);
        if (SystemClock.uptimeMillis() < until) handler().postDelayed(() -> beat(display, until), BOOST_AGAIN_MS);
        else held.remove(display);
    }

    static boolean idle(int display) {
        return !ActiveDisplays.has(SystemProperties.get("debug.popcan.hwc.active", ""), display);
    }

    static void wake(int display) {
        long end = SystemClock.uptimeMillis() + FRESH_MS;
        do {
            boosted.put(display, SystemClock.uptimeMillis());
            send(ActiveDisplays.boost(display));
            SystemClock.sleep(BOOST_AGAIN_MS);
        } while (SystemClock.uptimeMillis() < end);
    }

    static void streams(Supplier<IntStream> displays) {
        handler().post(ActiveDisplays.notice(displays, Hwc::send));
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
