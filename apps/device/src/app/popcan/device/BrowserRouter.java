package app.popcan.device;

import android.app.Activity;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.util.Log;
import android.view.Display;

public class BrowserRouter extends Activity {
    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        Intent in = getIntent();
        String from = getLaunchedFromPackage();
        if (from == null) {
            Uri ref = getReferrer();
            if (ref != null && "android-app".equals(ref.getScheme())) from = ref.getHost();
        }
        int display = getDisplay().getDisplayId();
        if (display == Display.DEFAULT_DISPLAY) display = Browser.displayOf(this, from, display);
        if (in.hasExtra("android.support.customtabs.extra.SESSION")) {
            Browser.tab(this, in, from, display);
        } else {
            String caller = from;
            int d = display;
            new Thread(() -> {
                try {
                    Browser.open(getApplicationContext(), d, in, caller, false);
                } catch (Exception e) {
                    Log.w(App.TAG, "browser route: " + e);
                }
            }, "popcan-browser").start();
        }
        finish();
    }
}
