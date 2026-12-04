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
        String passkey = getIntent().getStringExtra("passkey");
        if (passkey != null) passkey(passkey, getIntent().getStringExtra("rp"));
    }

    private static final String PK = "androidx.credentials.TYPE_PUBLIC_KEY_CREDENTIAL";

    private void passkey(String op, String rp) {
        if (rp == null) rp = "popcan.example";
        String challenge = android.util.Base64.encodeToString(("challenge-" + System.nanoTime()).getBytes(),
                android.util.Base64.URL_SAFE | android.util.Base64.NO_PADDING | android.util.Base64.NO_WRAP);
        android.credentials.CredentialManager cm = getSystemService(android.credentials.CredentialManager.class);
        Bundle data = new Bundle();
        if (op.equals("create")) {
            String json = "{\"challenge\":\"" + challenge + "\",\"rp\":{\"id\":\"" + rp + "\",\"name\":\"Probe\"},"
                    + "\"user\":{\"id\":\"dXNlci0x\",\"name\":\"ada@" + rp + "\",\"displayName\":\"Ada\"},"
                    + "\"pubKeyCredParams\":[{\"type\":\"public-key\",\"alg\":-7}],"
                    + "\"authenticatorSelection\":{\"residentKey\":\"required\",\"userVerification\":\"required\"}}";
            data.putString("androidx.credentials.BUNDLE_KEY_REQUEST_JSON", json);
            data.putString("androidx.credentials.BUNDLE_KEY_SUBTYPE", "androidx.credentials.BUNDLE_VALUE_SUBTYPE_CREATE_PUBLIC_KEY_CREDENTIAL_REQUEST");
            log("passkey challenge " + challenge);
            cm.createCredential(this, new android.credentials.CreateCredentialRequest.Builder(PK, data, data).build(), null,
                    getMainExecutor(), new android.os.OutcomeReceiver<android.credentials.CreateCredentialResponse,
                            android.credentials.CreateCredentialException>() {
                        @Override
                        public void onResult(android.credentials.CreateCredentialResponse r) {
                            log("passkey created " + r.getData().getString("androidx.credentials.BUNDLE_KEY_REGISTRATION_RESPONSE_JSON"));
                        }

                        @Override
                        public void onError(android.credentials.CreateCredentialException e) {
                            log("passkey create error " + e.getType() + " " + e.getMessage());
                        }
                    });
        } else {
            String json = "{\"challenge\":\"" + challenge + "\",\"rpId\":\"" + rp + "\",\"userVerification\":\"required\"}";
            data.putString("androidx.credentials.BUNDLE_KEY_REQUEST_JSON", json);
            data.putString("androidx.credentials.BUNDLE_KEY_SUBTYPE", "androidx.credentials.BUNDLE_VALUE_SUBTYPE_GET_PUBLIC_KEY_CREDENTIAL_OPTION");
            log("passkey challenge " + challenge);
            android.credentials.GetCredentialRequest req = new android.credentials.GetCredentialRequest.Builder(new Bundle())
                    .addCredentialOption(new android.credentials.CredentialOption.Builder(PK, data, data).build()).build();
            cm.getCredential(this, req, null, getMainExecutor(), new android.os.OutcomeReceiver<android.credentials.GetCredentialResponse,
                    android.credentials.GetCredentialException>() {
                @Override
                public void onResult(android.credentials.GetCredentialResponse r) {
                    log("passkey asserted " + r.getCredential().getData().getString("androidx.credentials.BUNDLE_KEY_AUTHENTICATION_RESPONSE_JSON"));
                }

                @Override
                public void onError(android.credentials.GetCredentialException e) {
                    log("passkey get error " + e.getType() + " " + e.getMessage());
                }
            });
        }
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
