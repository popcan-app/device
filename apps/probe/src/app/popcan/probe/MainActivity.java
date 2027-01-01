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
        if (state != null) {
            getIntent().removeExtra("print");
            getIntent().removeExtra("save");
        }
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
        if (net != null) Net.run(this, getIntent().getStringExtra("id") == null ? "-" : getIntent().getStringExtra("id"), net);
        if (getIntent().getBooleanExtra("opened", false)) log("opened from notification");
        String auth = getIntent().getStringExtra("auth");
        if (auth != null) authenticate();
        if (getIntent().hasExtra("notify")) notifyDemo();
        String web = getIntent().getStringExtra("web");
        if (web != null) startActivity(new android.content.Intent(this, WebActivity.class).setData(android.net.Uri.parse(web)));
        String signatures = getIntent().getStringExtra("signatures");
        if (signatures != null) signatures(signatures.isEmpty() ? getPackageName() : signatures);
        String write = getIntent().getStringExtra("write");
        if (write != null) write(Integer.parseInt(write));
        String hold = getIntent().getStringExtra("hold");
        if (hold != null) hold(getIntent().getStringExtra("id"), hold);
        String fill = getIntent().getStringExtra("fill");
        if (fill != null) fill(getIntent().getStringExtra("id"), fill, Integer.parseInt(getIntent().getStringExtra("count")));
        if (getIntent().hasExtra("launcher")) launcher(getIntent().getStringExtra("id"));
        if (getIntent().hasExtra("bars")) bars(getIntent().getStringExtra("id"));
        if (getIntent().hasExtra("sheet")) sheet(getIntent().getStringExtra("id"), getIntent().getStringExtra("sheet"));
        if (getIntent().hasExtra("print")) startActivity(new android.content.Intent(this, PrintActivity.class).putExtras(getIntent()));
        if (getIntent().hasExtra("save")) Saves.run(this, getIntent().getStringExtra("id"), getIntent().getStringExtra("save"), getIntent().getStringExtra("name"));
        if (getIntent().hasExtra("overlay")) overlay(getIntent().getStringExtra("id"));
        if (getIntent().hasExtra("popup")) popup(getIntent().getStringExtra("id"));
        if (getIntent().hasExtra("secure")) getWindow().setFlags("on".equals(getIntent().getStringExtra("secure")) ? android.view.WindowManager.LayoutParams.FLAG_SECURE : 0, android.view.WindowManager.LayoutParams.FLAG_SECURE);
        if (getIntent().hasExtra("sensitive")) sensitive(getIntent().getStringExtra("id"));
        if (getIntent().hasExtra("silent")) silent(Integer.parseInt(getIntent().getStringExtra("silent")));
        if (getIntent().hasExtra("keys")) keys(getIntent().getStringExtra("id"));
        if (getIntent().hasExtra("steps")) steps(getIntent().getStringExtra("id"));
        String password = getIntent().getStringExtra("password");
        if (password != null) password(password);
        if (getIntent().hasExtra("login")) login(getIntent().getStringExtra("id"), getIntent().getStringExtra("login"), getIntent().getStringExtra("focus"));
        if (getIntent().hasExtra("row")) row(getIntent().getStringExtra("id"));
        if (getIntent().hasExtra("reader")) reader(getIntent().getStringExtra("id"));
        String perms = getIntent().getStringExtra("perms");
        if (perms != null) perms(perms);
        String calendar = getIntent().getStringExtra("calendar");
        if (calendar != null) CalendarWrite.run(this, getIntent().getStringExtra("id"), calendar);
        String apk = getIntent().getStringExtra("install");
        if (apk != null) install(apk);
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
        if (cam != null) withPreview(getIntent().getStringExtra("preview"), surface -> camera(cam, surface));
        if (getIntent().hasExtra("record")) record();
        if (getIntent().hasExtra("binder")) program("binder", getIntent().getStringExtra("id"));
        if (getIntent().hasExtra("inside")) program("inside", getIntent().getStringExtra("id"));
        if (getIntent().hasExtra("dump")) dump(getIntent().getStringExtra("id"));
        if (getIntent().hasExtra("block")) block(getIntent().getStringExtra("id"), Integer.parseInt(getIntent().getStringExtra("block")));
        if (getIntent().hasExtra("stay")) startForegroundService(new android.content.Intent(this, Stay.class).putExtras(getIntent()));
        if (getIntent().hasExtra("leave")) stopService(new android.content.Intent(this, Stay.class));
        if (getIntent().hasExtra("alarm")) alarm(getIntent().getStringExtra("id"), Integer.parseInt(getIntent().getStringExtra("alarm")));
        if (getIntent().hasExtra("session")) session(getIntent().getStringExtra("id"), "playing".equals(getIntent().getStringExtra("session")));
        if (getIntent().hasExtra("call")) call(getIntent().getStringExtra("id"), "on".equals(getIntent().getStringExtra("call")));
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
        String cw = getIntent().getStringExtra("cw");
        if (cw != null) {
            android.content.Intent in = getIntent();
            String max = in.getStringExtra("max");
            ContactsWrite.run(this, in.getStringExtra("id") == null ? "-" : in.getStringExtra("id"), max == null ? 40 : Integer.parseInt(max),
                    in.getStringExtra("hidden"), in.getStringExtra("hphone"), in.getStringExtra("label"), in.getStringExtra("name"));
        }
        String tone = getIntent().getStringExtra("tone");
        if (tone != null) {
            android.content.Intent in = getIntent();
            Tone.play(in.getStringExtra("id") == null ? "-" : in.getStringExtra("id"), Double.parseDouble(tone), in.getIntExtra("seconds", 5),
                    in.getStringExtra("usage"), in.getStringExtra("capture"));
        }
        if (getIntent().hasExtra("contacts")) {
            android.content.Intent in = getIntent();
            new Thread(() -> contacts(in.getStringExtra("contacts"), in.getStringExtra("number"), in.getStringExtra("lookup"), in.getStringExtra("cid"))).start();
        }
    }

    private void contacts(String q, String number, String lookup, String cid) {
        android.net.Uri c = android.provider.ContactsContract.AUTHORITY_URI;
        String term = android.net.Uri.encode(q == null || q.isEmpty() ? "a" : q);
        java.util.List<String[]> uris = new java.util.ArrayList<>();
        uris.add(new String[] {"contacts", "content://com.android.contacts/contacts", "display_name"});
        uris.add(new String[] {"raw", "content://com.android.contacts/raw_contacts", "display_name"});
        uris.add(new String[] {"data", "content://com.android.contacts/data", "data1"});
        uris.add(new String[] {"phones", "content://com.android.contacts/data/phones", "data1"});
        uris.add(new String[] {"emails", "content://com.android.contacts/data/emails", "data1"});
        uris.add(new String[] {"entities", "content://com.android.contacts/raw_contact_entities", "data1"});
        uris.add(new String[] {"filter", "content://com.android.contacts/contacts/filter/" + term, "display_name"});
        uris.add(new String[] {"phonefilter", "content://com.android.contacts/data/phones/filter/" + term, "display_name"});
        uris.add(new String[] {"emailfilter", "content://com.android.contacts/data/emails/filter/" + term, "display_name"});
        uris.add(new String[] {"strequent", "content://com.android.contacts/contacts/strequent", "display_name"});
        uris.add(new String[] {"suggest", "content://com.android.contacts/search_suggest_query/" + term, "suggest_text_1"});
        uris.add(new String[] {"groups", "content://com.android.contacts/groups_summary", "summ_count"});
        uris.add(new String[] {"people", "content://contacts/people", "name"});
        uris.add(new String[] {"legacyphones", "content://contacts/phones", "number"});
        if (number != null) uris.add(new String[] {"phonelookup", "content://com.android.contacts/phone_lookup/" + android.net.Uri.encode(number), "display_name"});
        if (number != null) uris.add(new String[] {"enterpriselookup", "content://com.android.contacts/phone_lookup_enterprise/" + android.net.Uri.encode(number), "display_name"});
        if (cid != null) uris.add(new String[] {"byid", "content://com.android.contacts/contacts/" + cid, "display_name"});
        if (cid != null) uris.add(new String[] {"entity", "content://com.android.contacts/contacts/" + cid + "/entities", "data1"});
        if (lookup != null) uris.add(new String[] {"bylookup", "content://com.android.contacts/contacts/lookup/" + lookup, "display_name"});
        for (String[] u : uris) {
            StringBuilder sb = new StringBuilder("contacts " + u[0]);
            try (android.database.Cursor cur = getContentResolver().query(android.net.Uri.parse(u[1]), null, null, null, null)) {
                if (cur == null) {
                    sb.append(" null");
                } else {
                    sb.append(" n=").append(cur.getCount());
                    int i = cur.getColumnIndex(u[2]);
                    java.util.TreeSet<String> vals = new java.util.TreeSet<>();
                    while (i >= 0 && cur.moveToNext()) vals.add(String.valueOf(cur.getString(i)));
                    sb.append(" ").append(String.join("|", vals));
                }
            } catch (Exception e) {
                sb.append(" error ").append(e);
            }
            log(sb.toString());
        }
        if (lookup != null) vcard("vcard", android.net.Uri.withAppendedPath(android.provider.ContactsContract.Contacts.CONTENT_VCARD_URI, lookup));
        vcard("multivcard", android.net.Uri.withAppendedPath(android.provider.ContactsContract.Contacts.CONTENT_MULTI_VCARD_URI, android.net.Uri.encode(lookup == null ? "x" : lookup)));
        if (cid != null) vcard("photo", android.net.Uri.parse("content://com.android.contacts/contacts/" + cid + "/photo"));
        appsearch(q == null || q.isEmpty() ? "a" : q);
        log("contacts done");
    }

    private void appsearch(String q) {
        java.util.concurrent.CountDownLatch done = new java.util.concurrent.CountDownLatch(1);
        java.util.concurrent.Executor ex = Runnable::run;
        getSystemService(android.app.appsearch.AppSearchManager.class).createGlobalSearchSession(ex, r -> {
            if (!r.isSuccess()) {
                log("contacts appsearch error " + r.getErrorMessage());
                done.countDown();
                return;
            }
            android.app.appsearch.SearchResults res = r.getResultValue().search(q, new android.app.appsearch.SearchSpec.Builder().setResultCountPerPage(50).build());
            res.getNextPage(ex, page -> {
                StringBuilder sb = new StringBuilder("contacts appsearch");
                if (!page.isSuccess()) {
                    sb.append(" error ").append(page.getErrorMessage());
                } else {
                    sb.append(" n=").append(page.getResultValue().size());
                    for (android.app.appsearch.SearchResult x : page.getResultValue()) {
                        android.app.appsearch.GenericDocument d = x.getGenericDocument();
                        sb.append(" ").append(x.getPackageName()).append("/").append(d.getSchemaType()).append(":").append(d.getPropertyString("name"));
                    }
                }
                log(sb.toString());
                done.countDown();
            });
        });
        try {
            done.await(10, java.util.concurrent.TimeUnit.SECONDS);
        } catch (InterruptedException ignored) {
        }
    }

    private void vcard(String label, android.net.Uri u) {
        try (java.io.InputStream in = getContentResolver().openInputStream(u)) {
            String body = new String(in.readAllBytes(), java.nio.charset.StandardCharsets.UTF_8);
            StringBuilder names = new StringBuilder();
            for (String line : body.split("\r?\n")) if (line.startsWith("FN")) names.append(line.substring(line.indexOf(':') + 1)).append('|');
            log("contacts " + label + " bytes=" + body.length() + " " + names);
        } catch (Exception e) {
            log("contacts " + label + " error " + e.getClass().getSimpleName());
        }
    }

    private void withPreview(String kind, java.util.function.Consumer<android.view.Surface> run) {
        if ("surface".equals(kind)) {
            android.view.SurfaceView v = new android.view.SurfaceView(this);
            v.getHolder().addCallback(new android.view.SurfaceHolder.Callback() {
                @Override
                public void surfaceCreated(android.view.SurfaceHolder holder) {
                    holder.setFixedSize(640, 480);
                    run.accept(holder.getSurface());
                }

                @Override
                public void surfaceChanged(android.view.SurfaceHolder holder, int format, int width, int height) {}

                @Override
                public void surfaceDestroyed(android.view.SurfaceHolder holder) {}
            });
            root.addView(v, new LinearLayout.LayoutParams(640, 480));
        } else if ("texture".equals(kind)) {
            android.view.TextureView v = new android.view.TextureView(this);
            v.setSurfaceTextureListener(new android.view.TextureView.SurfaceTextureListener() {
                @Override
                public void onSurfaceTextureAvailable(android.graphics.SurfaceTexture st, int width, int height) {
                    st.setDefaultBufferSize(640, 480);
                    run.accept(new android.view.Surface(st));
                }

                @Override
                public void onSurfaceTextureSizeChanged(android.graphics.SurfaceTexture st, int width, int height) {}

                @Override
                public boolean onSurfaceTextureDestroyed(android.graphics.SurfaceTexture st) {
                    return true;
                }

                @Override
                public void onSurfaceTextureUpdated(android.graphics.SurfaceTexture st) {}
            });
            root.addView(v, new LinearLayout.LayoutParams(640, 480));
        } else {
            run.accept(null);
        }
    }

    private void camera(String facing, android.view.Surface preview) {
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
                        java.util.List<android.hardware.camera2.params.OutputConfiguration> outs = new java.util.ArrayList<>();
                        outs.add(new android.hardware.camera2.params.OutputConfiguration(r.getSurface()));
                        if (preview != null) {
                            b.addTarget(preview);
                            outs.add(new android.hardware.camera2.params.OutputConfiguration(preview));
                        }
                        d.createCaptureSession(new android.hardware.camera2.params.SessionConfiguration(
                                android.hardware.camera2.params.SessionConfiguration.SESSION_REGULAR, outs, getMainExecutor(),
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

    private static android.media.session.MediaSession session;

    private void session(String id, boolean playing) {
        if (session == null) session = new android.media.session.MediaSession(getApplicationContext(), "probe");
        session.setPlaybackState(new android.media.session.PlaybackState.Builder()
                .setState(playing ? android.media.session.PlaybackState.STATE_PLAYING : android.media.session.PlaybackState.STATE_PAUSED, 0, 1).build());
        session.setActive(true);
        log("session " + id + " " + playing);
    }

    private void call(String id, boolean on) {
        android.app.NotificationManager nm = getSystemService(android.app.NotificationManager.class);
        nm.createNotificationChannel(new android.app.NotificationChannel("call", "Calls", android.app.NotificationManager.IMPORTANCE_HIGH));
        if (on) {
            nm.notify(9, new android.app.Notification.Builder(this, "call").setSmallIcon(android.R.drawable.stat_sys_phone_call).setContentTitle("Ada")
                    .setCategory(android.app.Notification.CATEGORY_CALL).setOngoing(true).build());
        } else {
            nm.cancel(9);
        }
        log("call " + id + " " + on);
    }

    private void alarm(String id, int seconds) {
        android.app.PendingIntent fired = android.app.PendingIntent.getBroadcast(this, 3, new android.content.Intent(this, Receiver.class).setAction("alarm").putExtra("id", id),
                android.app.PendingIntent.FLAG_UPDATE_CURRENT | android.app.PendingIntent.FLAG_IMMUTABLE);
        getSystemService(android.app.AlarmManager.class).setAndAllowWhileIdle(android.app.AlarmManager.ELAPSED_REALTIME_WAKEUP, SystemClock.elapsedRealtime() + seconds * 1000L, fired);
        log("alarm set " + id);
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

    private static final String INSTALLED = "app.popcan.probe.INSTALLED";

    private void install(String name) {
        new Thread(() -> {
            try {
                java.io.File f = new java.io.File(getFilesDir(), new java.io.File(name).getName());
                android.content.pm.PackageInstaller pi = getPackageManager().getPackageInstaller();
                int sid = pi.createSession(new android.content.pm.PackageInstaller.SessionParams(android.content.pm.PackageInstaller.SessionParams.MODE_FULL_INSTALL));
                try (android.content.pm.PackageInstaller.Session s = pi.openSession(sid)) {
                    try (java.io.OutputStream out = s.openWrite("base.apk", 0, f.length()); java.io.InputStream in = new java.io.FileInputStream(f)) {
                        in.transferTo(out);
                        s.fsync(out);
                    }
                    android.content.Intent i = new android.content.Intent(INSTALLED).setClass(this, Receiver.class);
                    s.commit(android.app.PendingIntent.getBroadcast(this, sid, i,
                            android.app.PendingIntent.FLAG_MUTABLE | android.app.PendingIntent.FLAG_UPDATE_CURRENT).getIntentSender());
                }
                log("install committed " + f.getName());
            } catch (Exception e) {
                log("install error " + e);
            }
        }).start();
    }

    public static class Receiver extends android.content.BroadcastReceiver {
        @Override
        public void onReceive(android.content.Context c, android.content.Intent i) {
            if (INSTALLED.equals(i.getAction())) {
                int status = i.getIntExtra(android.content.pm.PackageInstaller.EXTRA_STATUS, -999);
                Log.i(TAG, "PROBE install status " + status);
                android.content.Intent confirm = i.getParcelableExtra(android.content.Intent.EXTRA_INTENT, android.content.Intent.class);
                if (status == android.content.pm.PackageInstaller.STATUS_PENDING_USER_ACTION && confirm != null) {
                    c.startActivity(confirm.addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK));
                }
                return;
            }
            if ("alarm".equals(i.getAction())) {
                Log.i(TAG, "PROBE alarm fired " + i.getStringExtra("id"));
                return;
            }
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
        android.os.CancellationSignal takeBack = new android.os.CancellationSignal();
        String after = getIntent().getStringExtra("takeback");
        if (after != null) root.postDelayed(takeBack::cancel, Long.parseLong(after));
        Bundle data = new Bundle();
        if (op.equals("create")) {
            String json = "{\"challenge\":\"" + challenge + "\",\"rp\":{\"id\":\"" + rp + "\",\"name\":\"Probe\"},"
                    + "\"user\":{\"id\":\"dXNlci0x\",\"name\":\"ada@" + rp + "\",\"displayName\":\"Ada\"},"
                    + "\"pubKeyCredParams\":[{\"type\":\"public-key\",\"alg\":-7}],"
                    + "\"authenticatorSelection\":{\"residentKey\":\"required\",\"userVerification\":\"required\"}}";
            data.putString("androidx.credentials.BUNDLE_KEY_REQUEST_JSON", json);
            data.putString("androidx.credentials.BUNDLE_KEY_SUBTYPE", "androidx.credentials.BUNDLE_VALUE_SUBTYPE_CREATE_PUBLIC_KEY_CREDENTIAL_REQUEST");
            log("passkey challenge " + challenge);
            cm.createCredential(this, new android.credentials.CreateCredentialRequest.Builder(PK, data, data).build(), takeBack,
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
            cm.getCredential(this, req, takeBack, getMainExecutor(), new android.os.OutcomeReceiver<android.credentials.GetCredentialResponse,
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

    private void launcher(String id) {
        StringBuilder b = new StringBuilder("launcher " + id);
        android.content.Intent main = new android.content.Intent(android.content.Intent.ACTION_MAIN).addCategory(android.content.Intent.CATEGORY_LAUNCHER);
        for (android.content.pm.ResolveInfo r : getPackageManager().queryIntentActivities(main, 0)) b.append(' ').append(r.activityInfo.packageName);
        log(b.toString());
    }

    private void bars(String id) {
        root.post(() -> {
            android.view.WindowInsets in = getWindow().getDecorView().getRootWindowInsets();
            int[] at = new int[2];
            getWindow().getDecorView().getLocationOnScreen(at);
            log("bars " + id + " window=" + at[1]
                    + " inset=" + in.getInsets(android.view.WindowInsets.Type.systemBars() | android.view.WindowInsets.Type.mandatorySystemGestures()
                            | android.view.WindowInsets.Type.tappableElement()).top);
        });
    }

    private void sheet(String id, String slide) {
        android.app.Dialog d = new android.app.Dialog(this);
        TextView close = new TextView(this);
        close.setText("Close");
        close.setGravity(android.view.Gravity.CENTER);
        close.setBackgroundColor(0xffffffff);
        close.setTextColor(0xff000000);
        close.setOnClickListener(v -> d.dismiss());
        android.widget.FrameLayout content = new android.widget.FrameLayout(this) {
            @Override
            public boolean dispatchTouchEvent(android.view.MotionEvent e) {
                if (e.getActionMasked() == android.view.MotionEvent.ACTION_DOWN) log("sheet " + id + " touch ACTION_DOWN");
                super.dispatchTouchEvent(e);
                return true;
            }
        };
        content.addView(close);
        d.setContentView(content);
        d.setCanceledOnTouchOutside(false);
        if (slide != null && !slide.isEmpty()) {
            long ms = Long.parseLong(slide);
            d.getOnBackInvokedDispatcher().registerOnBackInvokedCallback(android.window.OnBackInvokedDispatcher.PRIORITY_DEFAULT, () -> {
                log("sheet " + id + " closing");
                close.animate().translationY(close.getHeight()).setDuration(ms).withEndAction(d::dismiss);
            });
        }
        d.setOnDismissListener(x -> log("sheet " + id + " closed"));
        android.view.Window w = d.getWindow();
        w.setBackgroundDrawable(new android.graphics.drawable.ColorDrawable(0xffffffff));
        w.setGravity(android.view.Gravity.BOTTOM);
        w.setLayout(android.view.ViewGroup.LayoutParams.MATCH_PARENT, getResources().getDisplayMetrics().heightPixels * 3 / 10);
        w.addFlags(android.view.WindowManager.LayoutParams.FLAG_DIM_BEHIND | android.view.WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL);
        w.setDimAmount(0.6f);
        d.setOnShowListener(x -> log("sheet " + id + " shown"));
        d.show();
    }

    private void popup(String id) {
        root.post(() -> {
            TextView menu = new TextView(this);
            menu.setText("Menu");
            menu.setBackgroundColor(0xffffffff);
            menu.setTextColor(0xff000000);
            android.widget.PopupWindow p = new android.widget.PopupWindow(menu, getResources().getDisplayMetrics().widthPixels / 2,
                    getResources().getDisplayMetrics().heightPixels / 5);
            p.setFocusable(true);
            p.setEnterTransition(null);
            p.setExitTransition(null);
            p.setOnDismissListener(() -> log("popup " + id + " dismissed"));
            p.showAtLocation(root, android.view.Gravity.TOP | android.view.Gravity.END, 0, 0);
            log("popup " + id + " shown");
        });
    }

    private void sensitive(String id) {
        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setContentDescription("Marked box");
        box.setAccessibilityDataSensitive(android.view.View.ACCESSIBILITY_DATA_SENSITIVE_YES);
        TextView text = new TextView(this);
        text.setText("Marked text");
        text.setBackgroundColor(0xffff00ff);
        box.addView(text);
        android.widget.EditText field = new android.widget.EditText(this);
        field.setText("Marked value");
        field.setHint("Marked hint");
        box.addView(field);
        root.addView(box, 0);
        TextView plain = new TextView(this);
        plain.setText("Plain text");
        root.addView(plain, 0);
        root.post(() -> log("sensitive " + id + " shown"));
    }

    private void silent(int ms) {
        root.removeAllViews();
        status = null;
        root.addView(new SilentView(this, ms), new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.MATCH_PARENT));
    }

    private void keys(String id) {
        android.view.View v = new android.view.View(this);
        v.setFocusable(true);
        v.setFocusableInTouchMode(true);
        v.setOnKeyListener((w, code, e) -> {
            if (e.getAction() == android.view.KeyEvent.ACTION_DOWN) log("key " + id + " " + code);
            return code != android.view.KeyEvent.KEYCODE_BACK;
        });
        root.addView(v, 0, new LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, getResources().getDisplayMetrics().heightPixels / 4));
        v.requestFocus();
        root.postDelayed(() -> focused(v, id, 100), 1000);
    }

    private void focused(android.view.View v, String id, int looks) {
        boolean on = v.isFocused() && hasWindowFocus();
        if (on || looks == 0) log("keys " + id + " " + on);
        else root.postDelayed(() -> focused(v, id, looks - 1), 100);
    }

    private void reader(String id) {
        android.view.accessibility.AccessibilityManager am = getSystemService(android.view.accessibility.AccessibilityManager.class);
        am.addAccessibilityStateChangeListener(on -> log("reader " + id + " " + on));
        log("reader " + id + " " + am.isEnabled());
        String enabled = android.provider.Settings.Secure.getString(getContentResolver(), android.provider.Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES);
        log("listed " + id + " " + (enabled != null && enabled.contains("app.popcan.device/")));
    }

    private void steps(String id) {
        root.removeAllViews();
        status = null;
        android.widget.EditText name = new android.widget.EditText(this), password = new android.widget.EditText(this);
        name.setHint("user");
        name.setInputType(android.text.InputType.TYPE_CLASS_TEXT);
        name.setAutofillHints(android.view.View.AUTOFILL_HINT_USERNAME);
        password.setHint("password");
        password.setInputType(android.text.InputType.TYPE_CLASS_TEXT | android.text.InputType.TYPE_TEXT_VARIATION_PASSWORD);
        password.setAutofillHints(android.view.View.AUTOFILL_HINT_PASSWORD);
        android.widget.Button next = new android.widget.Button(this);
        next.setText("Next step");
        next.setOnClickListener(v -> {
            root.removeAllViews();
            root.addView(password);
            password.requestFocus();
            log("steps " + id + " second");
        });
        root.addView(name);
        root.addView(next);
        name.requestFocus();
    }

    private static final String PW = android.credentials.Credential.TYPE_PASSWORD_CREDENTIAL;

    private void password(String op) {
        android.credentials.CredentialManager cm = getSystemService(android.credentials.CredentialManager.class);
        Bundle data = new Bundle();
        if (op.equals("create")) {
            data.putString("androidx.credentials.BUNDLE_KEY_ID", "ada");
            data.putString("androidx.credentials.BUNDLE_KEY_PASSWORD", "typed-in-the-probe");
            cm.createCredential(this, new android.credentials.CreateCredentialRequest.Builder(PW, data, new Bundle()).build(), null,
                    getMainExecutor(), new android.os.OutcomeReceiver<android.credentials.CreateCredentialResponse,
                            android.credentials.CreateCredentialException>() {
                        @Override
                        public void onResult(android.credentials.CreateCredentialResponse r) {
                            log("password created");
                        }

                        @Override
                        public void onError(android.credentials.CreateCredentialException e) {
                            log("password create error " + e.getType());
                        }
                    });
            return;
        }
        android.credentials.GetCredentialRequest req = new android.credentials.GetCredentialRequest.Builder(new Bundle())
                .addCredentialOption(new android.credentials.CredentialOption.Builder(PW, data, new Bundle()).build()).build();
        cm.getCredential(this, req, null, getMainExecutor(), new android.os.OutcomeReceiver<android.credentials.GetCredentialResponse,
                android.credentials.GetCredentialException>() {
            @Override
            public void onResult(android.credentials.GetCredentialResponse r) {
                Bundle got = r.getCredential().getData();
                log("password got " + got.getString("androidx.credentials.BUNDLE_KEY_ID") + "|" + got.getString("androidx.credentials.BUNDLE_KEY_PASSWORD"));
            }

            @Override
            public void onError(android.credentials.GetCredentialException e) {
                log("password get error " + e.getType());
            }
        });
    }

    private void login(String id, String codeHint, String focus) {
        root.removeAllViews();
        status = null;
        String[] names = {"user", "password", "code"};
        String[] hints = {android.view.View.AUTOFILL_HINT_USERNAME, android.view.View.AUTOFILL_HINT_PASSWORD, codeHint};
        int text = android.text.InputType.TYPE_CLASS_TEXT;
        int[] types = {text, text | android.text.InputType.TYPE_TEXT_VARIATION_PASSWORD, text};
        android.widget.EditText[] fields = new android.widget.EditText[names.length];
        android.text.TextWatcher changed = new android.text.TextWatcher() {
            @Override
            public void beforeTextChanged(CharSequence s, int a, int b, int c) {}

            @Override
            public void onTextChanged(CharSequence s, int a, int b, int c) {}

            @Override
            public void afterTextChanged(android.text.Editable s) {
                log("login " + id + " " + fields[0].getText() + "|" + fields[1].getText() + "|" + fields[2].getText());
            }
        };
        for (int i = 0; i < names.length; i++) {
            fields[i] = new android.widget.EditText(this);
            fields[i].setHint(names[i]);
            fields[i].setInputType(types[i]);
            if (!codeHint.isEmpty()) fields[i].setAutofillHints(hints[i]);
            root.addView(fields[i]);
        }
        for (int i = 0; i < names.length; i++) {
            fields[i].addTextChangedListener(changed);
            if (names[i].equals(focus)) fields[i].requestFocus();
        }
        if (focus == null) fields[0].requestFocus();
    }

    private void row(String id) {
        int side = getResources().getDisplayMetrics().widthPixels / 4;
        LinearLayout items = new LinearLayout(this);
        for (int i = 0; i < 4; i++) {
            android.view.View v = new android.view.View(this);
            v.setContentDescription("Item " + i);
            items.addView(v, new LinearLayout.LayoutParams(side, side));
        }
        android.widget.HorizontalScrollView scroll = new android.widget.HorizontalScrollView(this);
        scroll.addView(items);
        root.addView(scroll, new LinearLayout.LayoutParams(side * 3 / 2, side));
        root.post(() -> log("row " + id + " shown"));
    }

    private void overlay(String id) {
        android.content.Context app = getApplicationContext();
        android.view.WindowManager wm = app.getSystemService(android.view.WindowManager.class);
        for (int i = 0; i < 2; i++) {
            android.view.View v = new android.view.View(app);
            v.setBackgroundColor(0xff3060a0);
            android.view.WindowManager.LayoutParams lp = new android.view.WindowManager.LayoutParams(
                    android.view.ViewGroup.LayoutParams.MATCH_PARENT, android.view.ViewGroup.LayoutParams.MATCH_PARENT,
                    android.view.WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
                    android.view.WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE | android.view.WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE,
                    android.graphics.PixelFormat.TRANSLUCENT);
            lp.alpha = 0.8f;
            lp.setTitle("PopcanProbeOverlay" + i);
            wm.addView(v, lp);
        }
        log("overlay " + id + " shown");
    }

    private void perms(String names) {
        StringBuilder b = new StringBuilder("perms " + getIntent().getStringExtra("id"));
        for (String n : names.split(",")) {
            b.append(' ').append(n).append('=').append(checkSelfPermission("android.permission." + n) == android.content.pm.PackageManager.PERMISSION_GRANTED ? 1 : 0);
        }
        log(b.toString());
    }

    private void write(int bytes) {
        byte[] b = new byte[bytes];
        new java.util.Random().nextBytes(b);
        for (java.io.File dir : new java.io.File[] {getFilesDir(), getCacheDir()}) {
            try (java.io.FileOutputStream f = new java.io.FileOutputStream(new java.io.File(dir, "written.bin"))) {
                f.write(b);
                f.getFD().sync();
            } catch (java.io.IOException e) {
                log("write error " + e);
                return;
            }
        }
        log("write " + getIntent().getStringExtra("id") + " done");
    }

    private static java.io.FileOutputStream held;

    private void hold(String id, String path) {
        try {
            new java.io.File(path).getParentFile().mkdirs();
            held = new java.io.FileOutputStream(path);
            held.write(1);
            log("hold " + id + " open");
        } catch (java.io.IOException e) {
            log("hold " + id + " " + e);
        }
    }

    private void fill(String id, String dir, int count) {
        new Thread(() -> {
            String said = "done";
            try {
                java.io.File d = new java.io.File(dir);
                if (!d.isDirectory() && !d.mkdirs()) throw new java.io.IOException("no " + d);
                for (int i = 0; i < count; i++) new java.io.FileOutputStream(new java.io.File(d, i + ".txt")).close();
            } catch (java.io.IOException e) {
                said = e.toString();
            }
            log("fill " + id + " " + said);
        }).start();
    }

    private void program(String name, String id) {
        new Thread(() -> {
            String said;
            try {
                Process p = new ProcessBuilder(getApplicationInfo().nativeLibraryDir + "/lib" + name + ".so").redirectErrorStream(true).start();
                said = new String(p.getInputStream().readAllBytes()).trim() + " exit=" + p.waitFor();
            } catch (Exception e) {
                said = "error " + e;
            }
            log(name + " " + id + " adb=" + android.provider.Settings.Global.getInt(getContentResolver(), android.provider.Settings.Global.ADB_ENABLED, 0) + " " + said);
        }).start();
    }

    private void dump(String id) {
        new Thread(() -> {
            try {
                String level = new String(java.nio.file.Files.readAllBytes(java.nio.file.Paths.get("/proc/sys/fs/suid_dumpable"))).trim();
                java.io.File dir = new java.io.File(getFilesDir(), "dump");
                dir.mkdirs();
                java.io.File bin = new java.io.File(dir, "toybox");
                java.nio.file.Files.copy(java.nio.file.Paths.get("/system/bin/toybox"), bin.toPath(), java.nio.file.StandardCopyOption.REPLACE_EXISTING);
                android.system.Os.chmod(bin.getPath(), 0100);
                Process p = new ProcessBuilder(bin.getPath(), "cat").start();
                java.util.regex.Matcher m = java.util.regex.Pattern.compile("pid=(\\d+)").matcher(p.toString());
                if (!m.find()) throw new IllegalStateException("no pid in " + p);
                int pid = Integer.parseInt(m.group(1));
                SystemClock.sleep(500);
                boolean hidden = !new java.io.File("/proc/" + pid).exists();
                android.os.Process.sendSignal(pid, 35);
                SystemClock.sleep(2000);
                p.getOutputStream().close();
                int exit = p.waitFor();
                log("dump " + id + " suid_dumpable=" + level + " hidden=" + hidden + " exit=" + exit);
            } catch (Exception e) {
                log("dump " + id + " error " + e);
            }
        }).start();
    }

    private void block(String id, int seconds) {
        log("block " + id + " pid=" + android.os.Process.myPid());
        root.post(() -> {
            SystemClock.sleep(seconds * 1000L);
            log("block " + id + " done");
        });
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
        Bundle slow = new Bundle();
        slow.putInt(android.nfc.NfcAdapter.EXTRA_READER_PRESENCE_CHECK_DELAY, 10_000);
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
                        long start = SystemClock.elapsedRealtime();
                        n.writeNdefMessage(new android.nfc.NdefMessage(android.nfc.NdefRecord.createTextRecord("en", "written by probe")));
                        line.append(" wrote ms=").append(SystemClock.elapsedRealtime() - start);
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
        }, android.nfc.NfcAdapter.FLAG_READER_NFC_A, slow);
        root.post(() -> log("nfc enabled=" + a.isEnabled()));
    }
}
