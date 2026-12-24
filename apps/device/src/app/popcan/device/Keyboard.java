package app.popcan.device;

import android.inputmethodservice.InputMethodService;
import android.os.Handler;
import android.os.Looper;
import android.util.Log;
import android.view.View;
import android.view.ViewGroup;
import android.view.inputmethod.EditorInfo;
import android.widget.FrameLayout;

public class Keyboard extends InputMethodService {
    static volatile Keyboard current;
    private View inset;
    private boolean wanted;

    @Override
    public void onCreate() {
        super.onCreate();
        current = this;
    }

    @Override
    public void onDestroy() {
        if (current == this) current = null;
        super.onDestroy();
    }

    @Override
    public View onCreateInputView() {
        FrameLayout root = new FrameLayout(this);
        inset = new View(this);
        inset.setBackgroundColor(getColor(R.color.inset));
        root.addView(inset, new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, Ime.insetPx(this)));
        return root;
    }

    void applyInset() {
        if (inset == null) return;
        ViewGroup.LayoutParams lp = inset.getLayoutParams();
        lp.height = Ime.insetPx(this);
        inset.setLayoutParams(lp);
    }

    @Override
    public boolean onEvaluateInputViewShown() {
        super.onEvaluateInputViewShown();
        return !Ime.suppressed(this);
    }

    @Override
    public boolean onShowInputRequested(int flags, boolean configChange) {
        if (Ime.suppressed(this)) {
            wanted = true;
            new Handler(Looper.getMainLooper()).post(() -> ask(false));
            return false;
        }
        return super.onShowInputRequested(flags, configChange);
    }

    // Android throws when the app that had the editor is gone: then there is nothing to show or hide.
    private void ask(boolean show) {
        try {
            if (show) requestShowSelf(0);
            else requestHideSelf(0);
        } catch (RuntimeException e) {
            Log.d(App.TAG, "keyboard: " + e);
        }
    }

    void suppress(boolean on) {
        if (on) {
            ask(false);
        } else if (wanted && getCurrentInputEditorInfo() != null && getCurrentInputEditorInfo().inputType != 0) {
            ask(true);
        }
        wanted = false;
        updateInputViewShown();
    }

    @Override
    public void onStartInput(EditorInfo info, boolean restarting) {
        super.onStartInput(info, restarting);
        if (!restarting) wanted = false;
        if (Ime.suppressed(this) && info.inputType != 0) Ime.started(info, restarting);
    }

    @Override
    public boolean onEvaluateFullscreenMode() {
        return false;
    }

    @Override
    public void onStartInputView(EditorInfo info, boolean restarting) {
        super.onStartInputView(info, restarting);
        applyInset();
        Ime.started(info, restarting);
    }

    @Override
    public void onFinishInput() {
        super.onFinishInput();
        wanted = false;
        Ime.finished();
    }

    @Override
    public void onWindowShown() {
        super.onWindowShown();
        Ime.visibility(true);
    }

    @Override
    public void onWindowHidden() {
        super.onWindowHidden();
        Ime.visibility(false);
    }

    @Override
    public void onUpdateSelection(int oldSelStart, int oldSelEnd, int newSelStart, int newSelEnd, int candStart, int candEnd) {
        super.onUpdateSelection(oldSelStart, oldSelEnd, newSelStart, newSelEnd, candStart, candEnd);
        Ime.selection(newSelStart, newSelEnd, candStart, candEnd);
    }
}
