package app.popcan.device;

import android.app.Activity;
import android.net.Uri;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;

public class ComposeActivity extends Activity {
    private final Handler main = new Handler(Looper.getMainLooper());
    private Compose.Request request;
    private boolean answered;
    private boolean forResult;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        forResult = getCallingActivity() != null;
        String caller = getCallingPackage();
        if (caller == null) {
            Uri ref = getReferrer();
            if (ref != null && "android-app".equals(ref.getScheme())) caller = ref.getHost();
        }
        String from = caller;
        boolean waits = forResult;
        new Thread(() -> {
            Compose.Request r = Compose.create(this, getIntent(), from, waits);
            main.post(() -> start(r, waits));
        }, "popcan-compose").start();
    }

    private void start(Compose.Request r, boolean forResult) {
        request = r;
        if (isFinishing() || isDestroyed()) {
            Compose.finished(this, r, true);
            return;
        }
        if (forResult) {
            r.waiting = this;
            main.postDelayed(this::finish, Compose.WAIT_MS);
        }
        Compose.event("compose.request", r.data);
        if (!forResult) {
            answered = true;
            finish();
        }
    }

    void answer(int result) {
        main.post(() -> {
            if (isFinishing()) return;
            answered = true;
            setResult(result);
            finish();
        });
    }

    @Override
    protected void onDestroy() {
        main.removeCallbacksAndMessages(null);
        if (request != null) {
            request.waiting = null;
            if (forResult) Compose.finished(this, request, answered);
        }
        super.onDestroy();
    }
}
