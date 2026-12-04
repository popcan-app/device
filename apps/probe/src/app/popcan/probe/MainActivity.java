package app.popcan.probe;

import android.app.Activity;
import android.hardware.biometrics.BiometricManager;
import android.hardware.biometrics.BiometricPrompt;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.util.Log;
import android.view.inputmethod.EditorInfo;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

public class MainActivity extends Activity {
    private static final String TAG = "PopcanProbe";
    private TextView status;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        root.setFitsSystemWindows(true);
        EditText edit = new EditText(this);
        edit.setHint("Message");
        edit.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_CAP_SENTENCES);
        edit.setImeOptions(EditorInfo.IME_ACTION_SEND);
        edit.setOnEditorActionListener((v, id, e) -> {
            log("action " + id + " text=" + v.getText());
            return true;
        });
        edit.addTextChangedListener(new TextWatcher() {
            @Override
            public void beforeTextChanged(CharSequence s, int a, int b, int c) {}

            @Override
            public void onTextChanged(CharSequence s, int a, int b, int c) {}

            @Override
            public void afterTextChanged(Editable s) {
                log("text " + s);
            }
        });
        status = new TextView(this);
        root.addView(edit);
        root.addView(status);
        setContentView(root);
        edit.requestFocus();
        String auth = getIntent().getStringExtra("auth");
        if (auth != null) authenticate();
    }

    private void authenticate() {
        int can = getSystemService(BiometricManager.class).canAuthenticate(BiometricManager.Authenticators.BIOMETRIC_STRONG);
        log("canAuthenticate " + can);
        new BiometricPrompt.Builder(this)
                .setTitle("Popcan probe")
                .setSubtitle("Prove it is you")
                .setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_STRONG)
                .setNegativeButton("Cancel", getMainExecutor(), (d, w) -> log("auth negative"))
                .build()
                .authenticate(new CancellationSignal(), getMainExecutor(), new BiometricPrompt.AuthenticationCallback() {
                    @Override
                    public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult r) {
                        log("auth succeeded type=" + r.getAuthenticationType());
                    }

                    @Override
                    public void onAuthenticationFailed() {
                        log("auth failed");
                    }

                    @Override
                    public void onAuthenticationError(int code, CharSequence msg) {
                        log("auth error " + code + " " + msg);
                    }
                });
    }

    private void log(String s) {
        Log.i(TAG, "PROBE " + s);
        if (status != null) status.setText(s);
    }
}
