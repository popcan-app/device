package app.popcan.probe;

import android.app.Activity;
import android.hardware.biometrics.BiometricManager;
import android.hardware.biometrics.BiometricPrompt;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.os.SystemClock;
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
    private LinearLayout root;

    @Override
    protected void onCreate(Bundle state) {
        super.onCreate(state);
        root = new LinearLayout(this);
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
        setIntent(expand(getIntent()));
        handle();
    }

    @Override
    protected void onNewIntent(android.content.Intent i) {
        super.onNewIntent(i);
        setIntent(expand(i));
        handle();
    }

    private static android.content.Intent expand(android.content.Intent i) {
        android.net.Uri u = i.getData();
        if (u == null || !"popcanprobe".equals(u.getScheme())) return i;
        for (String k : u.getQueryParameterNames()) {
            String v = u.getQueryParameter(k);
            if (k.equals("seconds")) i.putExtra(k, Integer.parseInt(v));
            else if (k.equals("opened") || k.equals("result") || k.equals("debug")) i.putExtra(k, Boolean.parseBoolean(v));
            else i.putExtra(k, v == null ? "" : v);
        }
        return i;
    }

    private void handle() {
        String net = getIntent().getStringExtra("net");
        if (net != null) Net.run(getIntent().getStringExtra("id") == null ? "-" : getIntent().getStringExtra("id"), net);
        if (getIntent().getBooleanExtra("opened", false)) log("opened from notification");
        String auth = getIntent().getStringExtra("auth");
        if (auth != null) authenticate();
        if (getIntent().hasExtra("notify")) notifyDemo();
        String signatures = getIntent().getStringExtra("signatures");
        if (signatures != null) signatures(signatures.isEmpty() ? getPackageName() : signatures);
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
        String cam = getIntent().getStringExtra("camera");
        if (cam != null) camera(cam);
        if (getIntent().hasExtra("record")) record();
        if (getIntent().hasExtra("nfc")) readTags();
        String open = getIntent().getStringExtra("open");
        if (open != null) root.postDelayed(() -> open(open, getIntent().getStringExtra("via")), 1500);
        if (getIntent().hasExtra("sensors")) {
            android.hardware.SensorManager sm = getSystemService(android.hardware.SensorManager.class);
            StringBuilder names = new StringBuilder("sensors");
            for (android.hardware.Sensor x : sm.getSensorList(android.hardware.Sensor.TYPE_ALL)) names.append(" ").append(x.getStringType().replace("android.sensor.", ""));
            log(names.toString());
            int[] types = {android.hardware.Sensor.TYPE_ACCELEROMETER, android.hardware.Sensor.TYPE_LIGHT, android.hardware.Sensor.TYPE_PROXIMITY,
                    android.hardware.Sensor.TYPE_ROTATION_VECTOR, android.hardware.Sensor.TYPE_STEP_COUNTER};
            final long[] last = new long[32];
            for (int ty : types) {
                android.hardware.Sensor x = sm.getDefaultSensor(ty);
                if (x == null) {
                    log("no sensor " + ty);
                    continue;
                }
                sm.registerListener(new android.hardware.SensorEventListener() {
                    @Override
                    public void onSensorChanged(android.hardware.SensorEvent e) {
                        long t = SystemClock.uptimeMillis();
                        if (t - last[ty] < 1000) return;
                        last[ty] = t;
                        log("sensor " + e.sensor.getStringType().replace("android.sensor.", "") + " " + java.util.Arrays.toString(e.values));
                    }

                    @Override
                    public void onAccuracyChanged(android.hardware.Sensor s, int a) {}
                }, x, android.hardware.SensorManager.SENSOR_DELAY_GAME);
            }
        }
        if (getIntent().hasExtra("location")) {
            android.location.LocationManager lm = getSystemService(android.location.LocationManager.class);
            log("location enabled " + lm.isLocationEnabled() + " providers " + lm.getProviders(true));
            for (String pr : new String[] {"gps", "network"}) {
                lm.requestLocationUpdates(pr, 500, 0, l -> log("location " + l.getProvider() + " " + l.getLatitude() + "," + l.getLongitude() + " acc " + l.getAccuracy()), android.os.Looper.getMainLooper());
            }
        }
        if (getIntent().hasExtra("gralloc")) {
            int[] fmts = {0x23, 0x32315659, 0x11, 0x10, 0x22, 1, 0x21, 0x36};
            long[] usages = {0x33, 0x3, 0x30, 0x103, 0x20000, 0x20033, 0x10033};
            for (int f : fmts) {
                StringBuilder sb = new StringBuilder("gralloc fmt 0x" + Integer.toHexString(f) + ":");
                for (long u : usages) {
                    boolean ok;
                    try {
                        android.hardware.HardwareBuffer hb = android.hardware.HardwareBuffer.create(f == 0x21 ? 65536 : 640, f == 0x21 ? 1 : 480, f, 1, u);
                        hb.close();
                        ok = true;
                    } catch (Throwable e) {
                        ok = false;
                    }
                    sb.append(" u0x").append(Long.toHexString(u)).append(ok ? "=ok" : "=no");
                }
                log(sb.toString());
            }
        }
        String passkey = getIntent().getStringExtra("passkey");
        if (passkey != null) passkey(passkey, getIntent().getStringExtra("rp"));
    }

    private void camera(String facing) {
        android.hardware.camera2.CameraManager cm = getSystemService(android.hardware.camera2.CameraManager.class);
        android.os.HandlerThread t = new android.os.HandlerThread("probe-camera");
        t.start();
        android.os.Handler h = new android.os.Handler(t.getLooper());
        try {
            String id = null;
            for (String c : cm.getCameraIdList()) {
                Integer f = cm.getCameraCharacteristics(c).get(android.hardware.camera2.CameraCharacteristics.LENS_FACING);
                boolean front = f != null && f == android.hardware.camera2.CameraCharacteristics.LENS_FACING_FRONT;
                if (front == facing.equals("front")) id = c;
            }
            log("camera ids " + java.util.Arrays.toString(cm.getCameraIdList()) + " using " + id);
            android.media.ImageReader r = android.media.ImageReader.newInstance(640, 480, android.graphics.ImageFormat.YUV_420_888, 4);
            final int[] n = {0};
            r.setOnImageAvailableListener(rd -> {
                android.media.Image img = rd.acquireLatestImage();
                if (img == null) return;
                n[0]++;
                if (n[0] % 15 == 1) log("camera frame " + n[0] + " " + img.getWidth() + "x" + img.getHeight() + " " + mean(img));
                img.close();
            }, h);
            cm.openCamera(id, new android.hardware.camera2.CameraDevice.StateCallback() {
                @Override
                public void onOpened(android.hardware.camera2.CameraDevice d) {
                    try {
                        android.hardware.camera2.CaptureRequest.Builder b = d.createCaptureRequest(android.hardware.camera2.CameraDevice.TEMPLATE_PREVIEW);
                        b.addTarget(r.getSurface());
                        d.createCaptureSession(new android.hardware.camera2.params.SessionConfiguration(
                                android.hardware.camera2.params.SessionConfiguration.SESSION_REGULAR,
                                java.util.List.of(new android.hardware.camera2.params.OutputConfiguration(r.getSurface())), getMainExecutor(),
                                new android.hardware.camera2.CameraCaptureSession.StateCallback() {
                                    @Override
                                    public void onConfigured(android.hardware.camera2.CameraCaptureSession s) {
                                        try {
                                            s.setRepeatingRequest(b.build(), null, h);
                                            h.postDelayed(() -> {
                                                d.close();
                                                log("camera closed after " + n[0] + " frames");
                                            }, getIntent().getIntExtra("seconds", 6) * 1000L);
                                        } catch (Exception e) {
                                            log("camera repeat error " + e);
                                        }
                                    }

                                    @Override
                                    public void onConfigureFailed(android.hardware.camera2.CameraCaptureSession s) {
                                        log("camera configure failed");
                                    }
                                }));
                    } catch (Exception e) {
                        log("camera session error " + e);
                    }
                }

                @Override
                public void onDisconnected(android.hardware.camera2.CameraDevice d) {
                    log("camera disconnected");
                }

                @Override
                public void onError(android.hardware.camera2.CameraDevice d, int e) {
                    log("camera error " + e);
                }
            }, h);
        } catch (Exception e) {
            log("camera error " + e);
        }
    }

    private static String mean(android.media.Image img) {
        StringBuilder sb = new StringBuilder();
        for (int p = 0; p < 3; p++) {
            android.media.Image.Plane pl = img.getPlanes()[p];
            java.nio.ByteBuffer b = pl.getBuffer();
            int w = p == 0 ? img.getWidth() : img.getWidth() / 2, hh = p == 0 ? img.getHeight() : img.getHeight() / 2;
            long sum = 0;
            int cnt = 0;
            for (int y = 0; y < hh; y += 4) {
                for (int x = 0; x < w; x += 4) {
                    int i = y * pl.getRowStride() + x * pl.getPixelStride();
                    if (i < b.limit()) {
                        sum += b.get(i) & 0xff;
                        cnt++;
                    }
                }
            }
            sb.append("YUV".charAt(p)).append('=').append(cnt == 0 ? 0 : sum / cnt).append(' ');
        }
        return sb.toString().trim();
    }

    private void record() {
        new Thread(() -> {
            int rate = 48000;
            int min = android.media.AudioRecord.getMinBufferSize(rate, android.media.AudioFormat.CHANNEL_IN_MONO, android.media.AudioFormat.ENCODING_PCM_16BIT);
            android.media.AudioRecord rec = new android.media.AudioRecord(android.media.MediaRecorder.AudioSource.MIC, rate,
                    android.media.AudioFormat.CHANNEL_IN_MONO, android.media.AudioFormat.ENCODING_PCM_16BIT, Math.max(min, rate));
            rec.startRecording();
            short[] buf = new short[rate / 2];
            int seconds = getIntent().getIntExtra("seconds", 6);
            for (int i = 0; i < seconds * 2; i++) {
                int n = rec.read(buf, 0, buf.length);
                double sum = 0;
                for (int j = 0; j < n; j++) sum += (double) buf[j] * buf[j];
                long rms = n > 0 ? Math.round(Math.sqrt(sum / n)) : -1;
                String line = "record read " + n + " rms " + rms;
                runOnUiThread(() -> log(line));
            }
            rec.stop();
            rec.release();
            runOnUiThread(() -> log("record done"));
        }).start();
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

    private void signatures(String pkg) {
        try {
            android.content.pm.PackageManager pm = getPackageManager();
            android.content.pm.PackageInfo a = pm.getPackageInfo(pkg, android.content.pm.PackageManager.GET_SIGNATURES);
            android.content.pm.PackageInfo b = pm.getPackageInfo(pkg, android.content.pm.PackageManager.GET_SIGNING_CERTIFICATES);
            log("signatures " + pkg + " signatures=" + sha256(a.signatures[0].toByteArray()) + " signingInfo=" + sha256(b.signingInfo.getApkContentsSigners()[0].toByteArray()));
        } catch (Exception e) {
            log("signatures " + pkg + " error " + e);
        }
    }

    private static String sha256(byte[] b) throws java.security.NoSuchAlgorithmException {
        StringBuilder s = new StringBuilder();
        for (byte x : java.security.MessageDigest.getInstance("SHA-256").digest(b)) s.append(String.format("%02x", x));
        return s.toString();
    }

    private void log(String s) {
        Log.i(TAG, "PROBE " + s);
        if (status != null) status.post(() -> status.setText(s));
    }

    private void open(String url, String via) {
        android.content.Intent i = new android.content.Intent(android.content.Intent.ACTION_VIEW, android.net.Uri.parse(url));
        try {
            if ("app".equals(via)) {
                getApplicationContext().startActivity(i.addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK));
            } else if ("package".equals(via)) {
                startActivity(i.setPackage("org.chromium.chrome"));
            } else if ("tab".equals(via)) {
                Bundle b = new Bundle();
                b.putBinder("android.support.customtabs.extra.SESSION", null);
                startActivity(i.putExtras(b).setPackage("org.chromium.chrome"));
            } else {
                startActivity(i);
            }
            log("open " + via + " " + url + " display=" + getDisplay().getDisplayId());
        } catch (Exception e) {
            log("open error " + e);
        }
    }

    private void readTags() {
        android.nfc.NfcAdapter a = android.nfc.NfcAdapter.getDefaultAdapter(this);
        if (a == null) {
            log("nfc none");
            return;
        }
        log("nfc enabled=" + a.isEnabled());
        a.enableReaderMode(this, tag -> {
            StringBuilder id = new StringBuilder();
            for (byte b : tag.getId()) id.append(String.format("%02X", b));
            StringBuilder line = new StringBuilder("nfc tag ").append(id).append(" ").append(String.join(",", tag.getTechList()));
            try {
                android.nfc.tech.Ndef n = android.nfc.tech.Ndef.get(tag);
                if (n != null) {
                    n.connect();
                    android.nfc.NdefMessage m = n.getNdefMessage();
                    if (m != null) for (android.nfc.NdefRecord r : m.getRecords()) {
                        android.net.Uri u = r.toUri();
                        line.append(" ndef=").append(u != null ? u.toString() : new String(r.getPayload(), java.nio.charset.StandardCharsets.UTF_8));
                    }
                    if (n.isWritable()) {
                        n.writeNdefMessage(new android.nfc.NdefMessage(android.nfc.NdefRecord.createTextRecord("en", "written by probe")));
                        line.append(" wrote");
                    }
                    n.close();
                } else {
                    android.nfc.tech.IsoDep d = android.nfc.tech.IsoDep.get(tag);
                    if (d != null) {
                        d.connect();
                        d.setTimeout(3000);
                        byte[] r = d.transceive(new byte[] {0x00, (byte) 0xA4, 0x04, 0x00, 0x07, (byte) 0xA0, 0x00, 0x00, 0x00, 0x03, 0x10, 0x10, 0x00});
                        StringBuilder h = new StringBuilder();
                        for (byte b : r) h.append(String.format("%02X", b));
                        line.append(" isodep=").append(h);
                        d.close();
                    }
                }
            } catch (Exception e) {
                line.append(" error=").append(e);
            }
            String done = line.toString();
            runOnUiThread(() -> log(done));
        }, android.nfc.NfcAdapter.FLAG_READER_NFC_A, null);
    }
}
