package app.popcan.device;

import android.accessibilityservice.AccessibilityService;
import android.content.Intent;
import android.view.accessibility.AccessibilityEvent;

public final class ReachService extends AccessibilityService {
    static volatile ReachService instance;

    @Override
    protected void onServiceConnected() {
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
