package app.popcan.device;

import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.os.Process;
import android.os.SystemClock;
import android.util.Log;
import java.io.IOException;

final class Sockets {
    static final int ANY_SYSTEM_UID = -1;

    private Sockets() {}

    static LocalServerSocket listen(String name) {
        long delay = 250;
        for (;;) {
            try {
                return new LocalServerSocket(name);
            } catch (IOException e) {
                Log.e(App.TAG, "listen @" + name + ": " + e.getMessage() + "; retrying");
            }
            SystemClock.sleep(delay);
            delay = Math.min(delay * 2, 5000);
        }
    }

    static void connect(LocalSocket s, String name, int uid) throws IOException {
        s.connect(new LocalSocketAddress(name));
        int got = s.getPeerCredentials().getUid();
        boolean ok = uid == ANY_SYSTEM_UID ? got % 100000 < Process.FIRST_APPLICATION_UID : got == uid;
        if (!ok) {
            Log.e(App.TAG, "@" + name + " is served by uid " + got + ", not trusted");
            throw new IOException("@" + name + " is not served by its helper");
        }
    }
}
