package app.popcan.device;

import android.app.ActivityManager;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.os.SystemClock;
import android.util.Log;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;

/** Android takes down an app's notifications when it hears of its install, so an app is only given out to be opened after that. */
final class Heard {
    private static final long WAIT_MS = 3000;

    private Heard() {}

    static void install(Context c, String pkg, int user) throws Exception {
        Context uc = Profiles.as(c, user);
        if (installed(uc, pkg)) {
            Profiles.link(c, pkg, user);
            return;
        }
        CountDownLatch sent = new CountDownLatch(1);
        BroadcastReceiver r = new BroadcastReceiver() {
            @Override
            public void onReceive(Context x, Intent i) {
                if (i.getData() != null && pkg.equals(i.getData().getSchemeSpecificPart())) sent.countDown();
            }
        };
        IntentFilter f = new IntentFilter(Intent.ACTION_PACKAGE_ADDED);
        f.addDataScheme("package");
        uc.registerReceiver(r, f, Context.RECEIVER_NOT_EXPORTED);
        try {
            Profiles.link(c, pkg, user);
            long start = SystemClock.elapsedRealtime();
            boolean all = sent.await(WAIT_MS, TimeUnit.MILLISECONDS) && delivered();
            if (!all) Log.w(App.TAG, "profile " + user + ": not everybody heard of " + pkg + " within " + (SystemClock.elapsedRealtime() - start) + " ms");
        } finally {
            uc.unregisterReceiver(r);
        }
    }

    private static boolean installed(Context c, String pkg) {
        try {
            c.getPackageManager().getPackageInfo(pkg, 0);
            return true;
        } catch (PackageManager.NameNotFoundException e) {
            return false;
        }
    }

    /** Waits until everybody has the broadcasts sent so far; a receiver that hangs must not hold the install up. */
    private static boolean delivered() throws InterruptedException {
        CountDownLatch done = new CountDownLatch(1);
        Thread t = new Thread(() -> {
            try {
                Object am = ActivityManager.class.getMethod("getService").invoke(null);
                am.getClass().getMethod("waitForBroadcastBarrier").invoke(am);
                done.countDown();
            } catch (ReflectiveOperationException e) {
                Log.w(App.TAG, "waiting for broadcasts: " + e);
            }
        }, "popcan-heard");
        t.setDaemon(true);
        t.start();
        return done.await(WAIT_MS, TimeUnit.MILLISECONDS);
    }
}
