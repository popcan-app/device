package app.popcan.device;

import android.app.Activity;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.util.Log;

public class CalendarActivity extends Activity {
    private static final int PER_USER = 100_000;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        Intent in = getIntent();
        String action = in == null ? null : in.getAction();
        if (Intent.ACTION_VIEW.equals(action)) {
            setResult(RESULT_OK);
            finish();
            return;
        }
        int uid = getLaunchedFromUid();
        int callerUser = uid >= 0 ? uid / PER_USER : 0;
        String callerPkg = getLaunchedFromPackage();
        if (callerPkg == null) callerPkg = getCallingPackage();
        if (callerPkg == null) {
            Uri ref = getReferrer();
            if (ref != null && "android-app".equals(ref.getScheme())) callerPkg = ref.getHost();
        }
        String from = callerPkg;
        new Thread(() -> {
            Uri created = null;
            try {
                created = CalendarSync.handleIntent(getApplicationContext(), in, from, callerUser);
                App app = App.instance;
                if (app != null) app.notifyCalendarChanged();
            } catch (RuntimeException e) {
                Log.w(App.TAG, "calendar intent: " + e);
            }
            Uri res = created;
            runOnUiThread(() -> {
                if (isFinishing() || isDestroyed()) return;
                if (res != null) setResult(RESULT_OK, new Intent().setData(res));
                else setResult(RESULT_CANCELED);
                finish();
            });
        }, "popcan-calendar").start();
    }
}
