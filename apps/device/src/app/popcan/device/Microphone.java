package app.popcan.device;

import android.content.Context;
import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioRecordingConfiguration;
import android.media.AudioTrack;
import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.Process;
import android.util.Log;
import java.io.BufferedInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.TreeSet;
import org.json.JSONArray;
import org.json.JSONObject;

final class Microphone {
    static final String SOCKET = "popcan.microphone";
    private static final int RATE = 48000;
    private static final int RULE_MATCH_ATTRIBUTE_CAPTURE_PRESET = 2;
    private static final int ROUTE_FLAG_LOOP_BACK = 2;
    private static final int[] PRESETS = {0, 1, 5, 6, 7, 9, 10};

    private static volatile AudioTrack track;
    private static volatile LocalSocket client;
    private static volatile JSONArray recording = new JSONArray();

    private Microphone() {}

    static void start(Context c) {
        HandlerThread t = new HandlerThread("popcan-microphone");
        t.start();
        Handler h = new Handler(t.getLooper());
        h.post(() -> {
            try {
                track = register(c);
                Log.i(App.TAG, "microphone replaced");
            } catch (Exception e) {
                Log.e(App.TAG, "microphone: " + (e.getCause() != null ? e.getCause() : e));
            }
            AudioManager am = c.getSystemService(AudioManager.class);
            am.registerAudioRecordingCallback(new AudioManager.AudioRecordingCallback() {
                @Override
                public void onRecordingConfigChanged(List<AudioRecordingConfiguration> configs) {
                    changed(configs);
                }
            }, h);
            changed(am.getActiveRecordingConfigurations());
        });
        Thread s = new Thread(Microphone::serve, "popcan-microphone-in");
        s.setDaemon(true);
        s.start();
    }

    static JSONObject status() throws Exception {
        return new JSONObject().put("available", track != null).put("streaming", client != null).put("recording", recording.length() > 0)
                .put("packages", recording);
    }

    private static void changed(List<AudioRecordingConfiguration> configs) {
        TreeSet<String> pkgs = new TreeSet<>();
        for (AudioRecordingConfiguration rc : configs) {
            try {
                Object p = AudioRecordingConfiguration.class.getMethod("getClientPackageName").invoke(rc);
                if (p != null) pkgs.add((String) p);
            } catch (ReflectiveOperationException e) {
                pkgs.add("");
            }
        }
        boolean was = recording.length() > 0;
        JSONArray now = new JSONArray(pkgs);
        boolean same = now.toString().equals(recording.toString());
        recording = now;
        if (same) return;
        try {
            if (!pkgs.isEmpty()) Server.emit("microphone.started", new JSONObject().put("packages", now));
            else if (was) Server.emit("microphone.stopped", new JSONObject());
        } catch (Exception ignored) {
        }
    }

    private static void serve() {
        LocalServerSocket server;
        try {
            server = new LocalServerSocket(SOCKET);
        } catch (IOException e) {
            Log.e(App.TAG, "listen @" + SOCKET, e);
            return;
        }
        for (;;) {
            try {
                LocalSocket s = server.accept();
                int uid = s.getPeerCredentials().getUid();
                if (uid != 0 && uid != Process.SHELL_UID && uid != Process.SYSTEM_UID) {
                    s.close();
                    continue;
                }
                LocalSocket old = client;
                client = s;
                if (old != null) old.close();
                Thread t = new Thread(() -> stream(s), "popcan-microphone-stream");
                t.setDaemon(true);
                t.start();
            } catch (IOException e) {
                Log.w(App.TAG, "accept @" + SOCKET, e);
            }
        }
    }

    private static void stream(LocalSocket s) {
        try {
            InputStream in = new BufferedInputStream(s.getInputStream(), 1 << 14);
            JSONObject hdr = new JSONObject(Camera.line(in));
            int channels = hdr.optInt("channels", 1);
            String error = null;
            if (track == null) error = "the microphone could not be replaced";
            else if (!hdr.optString("format", "s16le").equals("s16le")) error = "format: s16le";
            else if (hdr.optInt("rate", RATE) != RATE) error = "rate: 48000";
            else if (channels != 1 && channels != 2) error = "channels: 1 or 2";
            JSONObject r = error == null ? new JSONObject().put("ok", true) : new JSONObject().put("ok", false).put("error", error);
            s.getOutputStream().write((r + "\n").getBytes(StandardCharsets.UTF_8));
            if (error != null) return;
            int frame = channels * 2;
            byte[] buf = new byte[RATE / 50 * frame];
            byte[] stereo = channels == 1 ? new byte[buf.length * 2] : null;
            int have = 0;
            for (int n; (n = in.read(buf, have, buf.length - have)) > 0;) {
                have += n;
                int whole = have - have % frame;
                if (whole == 0) continue;
                AudioTrack t = track;
                if (stereo == null) {
                    t.write(buf, 0, whole);
                } else {
                    for (int i = 0, o = 0; i < whole; i += 2, o += 4) {
                        stereo[o] = stereo[o + 2] = buf[i];
                        stereo[o + 1] = stereo[o + 3] = buf[i + 1];
                    }
                    t.write(stereo, 0, whole * 2);
                }
                System.arraycopy(buf, whole, buf, 0, have - whole);
                have -= whole;
            }
        } catch (Exception e) {
            Log.d(App.TAG, "microphone stream: " + e);
        } finally {
            if (client == s) client = null;
            try {
                s.close();
            } catch (IOException ignored) {
            }
        }
    }

    private static AudioTrack register(Context c) throws Exception {
        AudioFormat format = new AudioFormat.Builder().setSampleRate(RATE).setChannelMask(AudioFormat.CHANNEL_OUT_STEREO)
                .setEncoding(AudioFormat.ENCODING_PCM_16BIT).build();
        Class<?> attrsBuilder = Class.forName("android.media.AudioAttributes$Builder");
        Class<?> ruleBuilder = Class.forName("android.media.audiopolicy.AudioMixingRule$Builder");
        Object rule = ruleBuilder.getConstructor().newInstance();
        for (int preset : PRESETS) {
            Object attrs = attrsBuilder.getConstructor().newInstance();
            attrsBuilder.getMethod("setCapturePreset", int.class).invoke(attrs, preset);
            attrs = attrsBuilder.getMethod("build").invoke(attrs);
            ruleBuilder.getMethod("addMixRule", int.class, Object.class).invoke(rule, RULE_MATCH_ATTRIBUTE_CAPTURE_PRESET, attrs);
        }
        rule = ruleBuilder.getMethod("build").invoke(rule);
        Class<?> mixClass = Class.forName("android.media.audiopolicy.AudioMix");
        Class<?> mixBuilder = Class.forName("android.media.audiopolicy.AudioMix$Builder");
        Object mix = mixBuilder.getConstructor(rule.getClass()).newInstance(rule);
        mixBuilder.getMethod("setFormat", AudioFormat.class).invoke(mix, format);
        mixBuilder.getMethod("setRouteFlags", int.class).invoke(mix, ROUTE_FLAG_LOOP_BACK);
        mix = mixBuilder.getMethod("build").invoke(mix);
        Class<?> policyClass = Class.forName("android.media.audiopolicy.AudioPolicy");
        Class<?> policyBuilder = Class.forName("android.media.audiopolicy.AudioPolicy$Builder");
        Object policy = policyBuilder.getConstructor(Context.class).newInstance(c);
        policyBuilder.getMethod("addMix", mixClass).invoke(policy, mix);
        policy = policyBuilder.getMethod("build").invoke(policy);
        int res = (int) AudioManager.class.getMethod("registerAudioPolicy", policyClass).invoke(c.getSystemService(AudioManager.class), policy);
        if (res != 0) throw new IllegalStateException("registerAudioPolicy: " + res);
        AudioTrack t = (AudioTrack) policyClass.getMethod("createAudioTrackSource", mixClass).invoke(policy, mix);
        t.play();
        return t;
    }
}
