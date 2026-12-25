package app.popcan.probe;

import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.Rect;
import android.view.View;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.accessibility.AccessibilityNodeProvider;

final class SilentView extends View {
    private static final int ROW = 120;
    private final Paint paint = new Paint();
    private boolean late;

    SilentView(Context c, int ms) {
        super(c);
        paint.setTextSize(48);
        setContentDescription("Silent view");
        postDelayed(() -> {
            late = true;
            invalidate();
        }, ms);
    }

    @Override
    protected void onDraw(Canvas c) {
        c.drawText(late ? "Came silently" : "Not yet", 40, getHeight() / 2f + 60, paint);
    }

    @Override
    public AccessibilityNodeProvider getAccessibilityNodeProvider() {
        return new AccessibilityNodeProvider() {
            @Override
            public AccessibilityNodeInfo createAccessibilityNodeInfo(int id) {
                AccessibilityNodeInfo n = id == HOST_VIEW_ID ? new AccessibilityNodeInfo(SilentView.this) : new AccessibilityNodeInfo(SilentView.this, id);
                if (id == HOST_VIEW_ID) {
                    onInitializeAccessibilityNodeInfo(n);
                    if (late) n.addChild(SilentView.this, 1);
                    return n;
                }
                int[] at = new int[2];
                getLocationOnScreen(at);
                n.setParent(SilentView.this);
                n.setPackageName(getContext().getPackageName());
                n.setClassName("android.widget.TextView");
                n.setText("Came silently");
                n.setBoundsInScreen(new Rect(at[0], at[1] + getHeight() / 2, at[0] + getWidth(), at[1] + getHeight() / 2 + ROW));
                n.setVisibleToUser(true);
                n.setEnabled(true);
                return n;
            }
        };
    }
}
