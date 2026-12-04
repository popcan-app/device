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
        root.setOnTouchListener((v, e) -> {
            int a = e.getActionMasked();
            if (a == android.view.MotionEvent.ACTION_DOWN || a == android.view.MotionEvent.ACTION_UP
                    || a == android.view.MotionEvent.ACTION_POINTER_DOWN || a == android.view.MotionEvent.ACTION_POINTER_UP) {
                log("touch " + android.view.MotionEvent.actionToString(a) + " display=" + v.getDisplay().getDisplayId()
                        + " pointers=" + e.getPointerCount() + " x=" + (int) e.getX() + " y=" + (int) e.getY() + " t=" + e.getEventTime());
            }
            return true;
        });
        setContentView(root);
        edit.requestFocus();
        if (getIntent().getBooleanExtra("opened", false)) log("opened from notification");
        String auth = getIntent().getStringExtra("auth");
        if (auth != null) authenticate();
        if (getIntent().hasExtra("notify")) notifyDemo();
        String fetch = getIntent().getStringExtra("fetch");
        if (fetch != null) {
            new Thread(() -> {
                try {
                    javax.net.ssl.HttpsURLConnection c = (javax.net.ssl.HttpsURLConnection) new java.net.URL(fetch).openConnection();
                    c.setConnectTimeout(5000);
                    c.setReadTimeout(5000);
                    String body = new String(c.getInputStream().readAllBytes());
                    int code = c.getResponseCode();
                    runOnUiThread(() -> log("fetch ok " + code + " " + body.trim()));
                } catch (Exception e) {
                    runOnUiThread(() -> log("fetch error " + e));
                }
            }).start();
        }
        String compose = getIntent().getStringExtra("compose");
        if (compose != null) compose(compose, getIntent().getBooleanExtra("result", false));
        String passkey = getIntent().getStringExtra("passkey");
        if (passkey != null) passkey(passkey, getIntent().getStringExtra("rp"));
    }

    private void notifyDemo() {
        android.app.NotificationManager nm = getSystemService(android.app.NotificationManager.class);
        nm.createNotificationChannel(new android.app.NotificationChannel("chat", "Chat", android.app.NotificationManager.IMPORTANCE_HIGH));
        int f = android.app.PendingIntent.FLAG_UPDATE_CURRENT;
        android.app.PendingIntent open = android.app.PendingIntent.getActivity(this, 0,
                new android.content.Intent(this, MainActivity.class).putExtra("opened", true), f | android.app.PendingIntent.FLAG_IMMUTABLE);
        android.app.PendingIntent like = android.app.PendingIntent.getBroadcast(this, 1,
                new android.content.Intent(this, Receiver.class).setAction("like"), f | android.app.PendingIntent.FLAG_IMMUTABLE);
        android.app.PendingIntent reply = android.app.PendingIntent.getBroadcast(this, 2,
                new android.content.Intent(this, Receiver.class).setAction("reply"), f | android.app.PendingIntent.FLAG_MUTABLE);
        android.app.RemoteInput input = new android.app.RemoteInput.Builder("text").setLabel("Reply").build();
        android.app.Notification n = new android.app.Notification.Builder(this, "chat")
                .setSmallIcon(android.R.drawable.stat_notify_chat).setContentTitle("Ada").setContentText("Lunch at noon?")
                .setContentIntent(open).setAutoCancel(true)
                .addAction(new android.app.Notification.Action.Builder(null, "Like", like).build())
                .addAction(new android.app.Notification.Action.Builder(null, "Reply", reply).addRemoteInput(input).build())
                .build();
        nm.notify(7, n);
        log("notified");
    }

    public static class Receiver extends android.content.BroadcastReceiver {
        @Override
        public void onReceive(android.content.Context c, android.content.Intent i) {
            Bundle r = android.app.RemoteInput.getResultsFromIntent(i);
            Log.i(TAG, "PROBE action " + i.getAction() + (r != null ? " text=" + r.getCharSequence("text") : ""));
        }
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

    private void compose(String kind, boolean result) {
        android.content.Intent i;
        switch (kind) {
            case "mailto":
                i = new android.content.Intent(android.content.Intent.ACTION_SENDTO,
                        android.net.Uri.parse("mailto:ada@example.com?cc=bob@example.com&subject=Hello&body=Hi%20there"));
                break;
            case "sms":
                i = new android.content.Intent(android.content.Intent.ACTION_SENDTO, android.net.Uri.parse("smsto:+15550100"))
                        .putExtra("sms_body", "Code 1234");
                break;
            case "dial":
                i = new android.content.Intent(android.content.Intent.ACTION_DIAL, android.net.Uri.parse("tel:+1 555 0100"));
                break;
            default:
                java.io.File f = new java.io.File(getCacheDir(), "note.txt");
                try (java.io.FileOutputStream o = new java.io.FileOutputStream(f)) {
                    o.write("attached text".getBytes());
                } catch (java.io.IOException e) {
                    log("compose error " + e);
                    return;
                }
                android.net.Uri u = android.net.Uri.parse("content://app.popcan.probe.files/note.txt");
                i = new android.content.Intent(android.content.Intent.ACTION_SEND).setType("message/rfc822")
                        .putExtra(android.content.Intent.EXTRA_EMAIL, new String[] {"ada@example.com"})
                        .putExtra(android.content.Intent.EXTRA_SUBJECT, "Report")
                        .putExtra(android.content.Intent.EXTRA_TEXT, "See attached")
                        .putExtra(android.content.Intent.EXTRA_STREAM, u)
                        .addFlags(android.content.Intent.FLAG_GRANT_READ_URI_PERMISSION);
        }
        try {
            if (result) startActivityForResult(i, 7);
            else startActivity(i);
            log("compose started " + kind + " result=" + result);
        } catch (android.content.ActivityNotFoundException e) {
            log("compose error no handler");
        }
    }

    @Override
    protected void onActivityResult(int request, int code, android.content.Intent data) {
        log("compose result " + request + " " + code);
    }

    private void log(String s) {
        Log.i(TAG, "PROBE " + s);
        if (status != null) status.setText(s);
    }
}
