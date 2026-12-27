package app.popcan.device;

import android.os.Handler;
import android.os.HandlerThread;
import android.os.Process;
import android.util.Log;

final class Bg {
    private static volatile Handler handler;

    private Bg() {}

    static Runnable quiet(String what, Runnable r) {
        return () -> {
            try {
                r.run();
            } catch (RuntimeException e) {
                Log.w(App.TAG, what + ": " + e);
            }
        };
    }

    static Handler handler() {
        Handler h = handler;
        if (h != null) return h;
        synchronized (Bg.class) {
            if (handler == null) {
                HandlerThread t = new HandlerThread("popcan-bg", Process.THREAD_PRIORITY_BACKGROUND);
                t.setDaemon(true);
                t.start();
                handler = new Handler(t.getLooper());
            }
            return handler;
        }
    }
}
