package app.popcan.device;

import android.accessibilityservice.AccessibilityService;
import android.content.Intent;
import android.view.accessibility.AccessibilityEvent;

public final class ReachService extends AccessibilityService {
    static volatile ReachService instance;
    private boolean destroyed;

    @Override
    protected void onServiceConnected() {
        // A service turned off at once hears that it is connected after it was destroyed.
        if (destroyed) return;
        instance = this;
        Ui.listening();
        Reach.serviceChanged();
    }

    @Override
    public void onAccessibilityEvent(AccessibilityEvent event) {
        Ui.onEvent(event, true);
    }

    @Override
    public void onInterrupt() {}

    @Override
    public boolean onUnbind(Intent intent) {
        gone();
        return super.onUnbind(intent);
    }

    @Override
    public void onDestroy() {
        destroyed = true;
        gone();
        super.onDestroy();
    }

    private void gone() {
        if (instance != this) return;
        instance = null;
        Ui.listening();
        Reach.serviceChanged();
    }
}
