package app.popcan.device;

import android.hardware.face.Face;
import android.hardware.face.FaceManager;
import android.hardware.fingerprint.Fingerprint;
import android.hardware.fingerprint.FingerprintEnrollOptions;
import android.hardware.fingerprint.FingerprintManager;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.os.CancellationSignal;
import android.os.SystemClock;
import android.util.Log;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.TimeUnit;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

final class Biometrics {
    private static final int HAT_LENGTH = 69;
    private static final int ENROLL_REASON_SETTINGS = 2;

    private final App app;
    private final Hal fingerprint = new Hal("fingerprint");
    private final Hal face = new Hal("face");

    Biometrics(App app) {
        this.app = app;
    }

    void start() {
        fingerprint.start();
        face.start();
    }

    private Hal hal(String modality) throws Server.Failure {
        if ("fingerprint".equals(modality)) return fingerprint;
        if ("face".equals(modality)) return face;
        throw new Server.Failure("bad_params", "modality must be fingerprint or face");
    }

    JSONObject status() throws JSONException {
        JSONObject s = new JSONObject();
        s.put("fingerprint", modalityStatus(fingerprint));
        s.put("face", modalityStatus(face));
        return s;
    }

    private JSONObject modalityStatus(Hal h) throws JSONException {
        JSONObject m = new JSONObject();
        m.put("connected", h.connected);
        JSONArray ids = new JSONArray();
        if (h == fingerprint) {
            FingerprintManager fm = app.getSystemService(FingerprintManager.class);
            m.put("hardware", fm != null && fm.isHardwareDetected());
            if (fm != null) {
                List<Fingerprint> l = fm.getEnrolledFingerprints(0);
                if (l != null) for (Fingerprint f : l) ids.put(f.getBiometricId());
            }
        } else {
            FaceManager fm = app.getSystemService(FaceManager.class);
            m.put("hardware", fm != null && fm.isHardwareDetected());
            if (fm != null) {
                List<Face> l = fm.getEnrolledFaces(0);
                if (l != null) for (Face f : l) ids.put(f.getBiometricId());
            }
        }
        m.put("enrolled", ids);
        JSONObject p = h.pending();
        if (p != null) m.put("pending", p);
        return m;
    }

    JSONObject enroll(JSONObject p) throws Exception {
        String modality = p.optString("modality", "fingerprint");
        hal(modality);
        int user = p.optInt("user", 0);
        CompletableFuture<Void> done = new CompletableFuture<>();
        CancellationSignal cancel = new CancellationSignal();
        app.main.post(() -> {
            try {
                byte[] hat = new byte[HAT_LENGTH];
                if (modality.equals("fingerprint")) {
                    FingerprintManager fm = app.getSystemService(FingerprintManager.class);
                    fm.enroll(hat, cancel, user, new FingerprintManager.EnrollmentCallback() {
                        @Override
                        public void onEnrollmentError(int code, CharSequence msg) {
                            done.completeExceptionally(new Server.Failure("enroll_failed", code + ": " + msg));
                        }

                        @Override
                        public void onEnrollmentProgress(int remaining) {
                            if (remaining == 0) done.complete(null);
                        }
                    }, ENROLL_REASON_SETTINGS, new FingerprintEnrollOptions.Builder().setEnrollReason(ENROLL_REASON_SETTINGS).build());
                } else {
                    FaceManager fm = app.getSystemService(FaceManager.class);
                    fm.enroll(user, hat, cancel, new FaceManager.EnrollmentCallback() {
                        @Override
                        public void onEnrollmentError(int code, CharSequence msg) {
                            done.completeExceptionally(new Server.Failure("enroll_failed", code + ": " + msg));
                        }

                        @Override
                        public void onEnrollmentProgress(int remaining) {
                            if (remaining == 0) done.complete(null);
                        }
                    }, new int[0]);
                }
            } catch (RuntimeException e) {
                done.completeExceptionally(e);
            }
        });
        try {
            done.get(15, TimeUnit.SECONDS);
        } catch (java.util.concurrent.TimeoutException e) {
            cancel.cancel();
            throw new Server.Failure("timeout", "enrollment did not finish");
        } catch (java.util.concurrent.ExecutionException e) {
            if (e.getCause() instanceof Exception) throw (Exception) e.getCause();
            throw e;
        }
        SystemClock.sleep(200);
        return modalityStatus(hal(modality));
    }

    JSONObject remove(JSONObject p) throws Exception {
        String modality = p.optString("modality", "fingerprint");
        hal(modality);
        int user = p.optInt("user", 0);
        CompletableFuture<Void> done = new CompletableFuture<>();
        app.main.post(() -> {
            if (modality.equals("fingerprint")) {
                app.getSystemService(FingerprintManager.class).removeAll(user, new FingerprintManager.RemovalCallback() {
                    @Override
                    public void onRemovalError(Fingerprint fp, int code, CharSequence msg) {
                        done.completeExceptionally(new Server.Failure("remove_failed", code + ": " + msg));
                    }

                    @Override
                    public void onRemovalSucceeded(Fingerprint fp, int remaining) {
                        if (remaining == 0) done.complete(null);
                    }
                });
            } else {
                app.getSystemService(FaceManager.class).removeAll(user, new FaceManager.RemovalCallback() {
                    @Override
                    public void onRemovalError(Face f, int code, CharSequence msg) {
                        done.completeExceptionally(new Server.Failure("remove_failed", code + ": " + msg));
                    }

                    @Override
                    public void onRemovalSucceeded(Face f, int remaining) {
                        if (remaining == 0) done.complete(null);
                    }
                });
            }
        });
        try {
            done.get(10, TimeUnit.SECONDS);
        } catch (java.util.concurrent.ExecutionException e) {
            if (e.getCause() instanceof Exception) throw (Exception) e.getCause();
            throw e;
        }
        return modalityStatus(hal(modality));
    }

    JSONObject respond(JSONObject p) throws Exception {
        String result = p.getString("result");
        if (!result.equals("match") && !result.equals("no_match")) {
            throw new Server.Failure("bad_params", "result must be match or no_match");
        }
        Hal h;
        if (p.has("modality")) {
            h = hal(p.getString("modality"));
        } else if (fingerprint.pending() != null) {
            h = fingerprint;
        } else if (face.pending() != null) {
            h = face;
        } else {
            throw new Server.Failure("nothing_pending", "no authentication is waiting for an answer");
        }
        JSONObject pending = h.pending();
        if (pending == null) throw new Server.Failure("nothing_pending", "no " + h.modality + " authentication is waiting");
        h.send(result.equals("match") ? "match" : "nomatch");
        return new JSONObject().put("modality", h.modality).put("answered", pending);
    }

    private final class Hal {
        final String modality;
        volatile boolean connected;
        private volatile JSONObject pending;
        private OutputStream out;

        Hal(String modality) {
            this.modality = modality;
        }

        JSONObject pending() {
            return pending;
        }

        synchronized void send(String line) throws Server.Failure {
            if (out == null) throw new Server.Failure("hal_unavailable", modality + " HAL is not connected");
            try {
                out.write((line + "\n").getBytes(StandardCharsets.UTF_8));
                out.flush();
            } catch (IOException e) {
                throw new Server.Failure("hal_unavailable", e.toString());
            }
        }

        void start() {
            Thread t = new Thread(this::loop, "popcan-hal-" + modality);
            t.setDaemon(true);
            t.start();
        }

        private void loop() {
            for (;;) {
                try (LocalSocket s = new LocalSocket()) {
                    s.connect(new LocalSocketAddress("popcan.biometrics." + modality));
                    synchronized (this) {
                        out = s.getOutputStream();
                    }
                    connected = true;
                    BufferedReader in = new BufferedReader(new InputStreamReader(s.getInputStream(), StandardCharsets.UTF_8));
                    String line;
                    while ((line = in.readLine()) != null) handle(line);
                } catch (IOException e) {
                    Log.d(App.TAG, modality + " HAL: " + e);
                } finally {
                    synchronized (this) {
                        out = null;
                    }
                    connected = false;
                    pending = null;
                }
                SystemClock.sleep(1000);
            }
        }

        private void handle(String line) {
            String[] f = line.split(" ");
            try {
                JSONObject d = new JSONObject().put("modality", modality);
                switch (f[0]) {
                    case "auth":
                        d.put("kind", "authenticate").put("user", Integer.parseInt(f[1])).put("operationId", Long.parseLong(f[2]));
                        pending = d;
                        app.server.event("biometric.prompt", d);
                        break;
                    case "detect":
                        d.put("kind", "detect").put("user", Integer.parseInt(f[1]));
                        pending = d;
                        app.server.event("biometric.prompt", d);
                        break;
                    case "cancel":
                        pending = null;
                        app.server.event("biometric.cancel", d);
                        break;
                    case "ok":
                        if (f.length > 1 && f[1].equals("match")) pending = null;
                        app.server.event("biometric.answered", d.put("result", f.length > 1 && f[1].equals("match") ? "match" : "no_match"));
                        break;
                    case "enrolled":
                        app.server.event("biometric.enrolled", d.put("user", Integer.parseInt(f[1])).put("id", Integer.parseInt(f[2])));
                        break;
                    default:
                        break;
                }
            } catch (JSONException | RuntimeException e) {
                Log.w(App.TAG, "HAL line " + line + ": " + e);
            }
        }
    }
}
