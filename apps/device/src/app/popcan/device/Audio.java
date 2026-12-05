package app.popcan.device;

import android.content.Context;
import android.media.AudioFormat;
import android.media.AudioManager;
import android.media.AudioRecord;
import android.media.MediaCodec;
import android.media.MediaFormat;
import android.net.LocalSocket;
import android.util.Base64;
import android.util.Log;
import java.io.BufferedInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.ByteBuffer;
import java.util.Set;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.TimeUnit;
import org.json.JSONObject;

final class Audio {
    static final String SOCKET = "popcan.audio";
    static final int MAX_CLIENTS = 4;
    private static final int CHUNK = Pcm.RATE / 50 * 4;
    private static final int QUEUE = 100;
    private static final int RULE_MATCH_ATTRIBUTE_USAGE = 1;
    private static final int ROUTE_FLAG_LOOP_BACK = 2;
    private static final int[] USAGES = {0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 16};
    private static final String OPUS = "audio/opus";
    private static final byte[] END = new byte[0];

    private static App app;
    private static final Object lock = new Object();
    private static final Set<Client> clients = ConcurrentHashMap.newKeySet();
    private static Capture capture;

    private static final class Client {
        final LocalSocket sock;
        final ArrayBlockingQueue<byte[]> queue = new ArrayBlockingQueue<>(QUEUE);
        volatile boolean stop;

        Client(LocalSocket sock) {
            this.sock = sock;
        }

        void push(byte[] chunk) {
            if (stop) return;
            if (!queue.offer(chunk)) {
                stop = true;
                queue.clear();
                queue.offer(END);
                try {
                    sock.shutdownOutput();
                } catch (IOException ignored) {
                }
            }
        }
    }

    private static final class Capture {
        final Object policy;
        final AudioRecord record;
        final Thread thread;
        volatile boolean stop;

        Capture(Object policy, AudioRecord record) {
            this.policy = policy;
            this.record = record;
            this.thread = new Thread(this::run, "popcan-audio-capture");
        }

        void run() {
            byte[] buf = new byte[CHUNK];
            int have = 0;
            while (!stop) {
                int n = record.read(buf, have, CHUNK - have, AudioRecord.READ_BLOCKING);
                if (n < 0) {
                    Log.w(App.TAG, "audio: read " + n);
                    break;
                }
                have += n;
                if (have < CHUNK) continue;
                byte[] chunk = buf.clone();
                have = 0;
                for (Client c : clients) c.push(chunk);
            }
            for (Client c : clients) {
                c.stop = true;
                c.queue.offer(END);
            }
        }
    }

    private Audio() {}

    static void start(App a) {
        app = a;
        Ops.serve(SOCKET, MAX_CLIENTS, Audio::session);
    }

    private static int range(JSONObject h, String key, int def, int lo, int hi) throws Server.Failure {
        if (!h.has(key)) return def;
        Object v = h.opt(key);
        if (!(v instanceof Number) || ((Number) v).intValue() < lo || ((Number) v).intValue() > hi) {
            throw new Server.Failure("bad_params", key + " must be " + lo + " to " + hi);
        }
        return ((Number) v).intValue();
    }

    private static void session(LocalSocket sock) {
        OutputStream out = null;
        Client client = null;
        MediaCodec codec = null;
        try {
            sock.setSoTimeout(30000);
            InputStream in = new BufferedInputStream(sock.getInputStream());
            out = sock.getOutputStream();
            JSONObject h;
            try {
                h = new JSONObject(DataHelper.line(in, 4096));
            } catch (org.json.JSONException e) {
                throw new Server.Failure("bad_params", "the request is not a JSON object");
            }
            String format = h.optString("format", "");
            if (!format.equals("opus") && !format.equals("pcm")) throw new Server.Failure("bad_params", "format must be opus or pcm");
            int rate = range(h, "sampleRate", Pcm.RATE, 8000, Pcm.RATE);
            if (!Pcm.validRate(rate)) throw new Server.Failure("bad_params", "sampleRate must be 8000, 12000, 16000, 24000 or 48000");
            int channels = range(h, "channels", 2, 1, 2);
            int bitrate = range(h, "bitrate", channels * 64000, 6000, 510000);
            if (format.equals("opus")) codec = opus(rate, channels, bitrate);
            sock.setSoTimeout(0);
            client = new Client(sock);
            join(client);
            if (codec == null) {
                Ops.reply(out, new JSONObject().put("ok", true).put("format", "pcm").put("encoding", "s16le").put("sampleRate", rate)
                        .put("channels", channels));
                pcm(client, out, rate, channels);
            } else {
                encode(client, out, codec, rate, channels, bitrate);
            }
        } catch (Server.Failure f) {
            if (out != null) {
                try {
                    Ops.reply(out, Ops.refusal(f.code, f.getMessage()));
                } catch (IOException ignored) {
                }
            }
        } catch (Exception e) {
            Log.d(App.TAG, "audio: " + e);
        } finally {
            if (client != null) leave(client);
            if (codec != null) {
                try {
                    codec.stop();
                } catch (IllegalStateException ignored) {
                }
                codec.release();
            }
        }
    }

    private static MediaCodec opus(int rate, int channels, int bitrate) throws Server.Failure {
        MediaCodec codec = null;
        try {
            codec = MediaCodec.createEncoderByType(OPUS);
            MediaFormat f = MediaFormat.createAudioFormat(OPUS, rate, channels);
            f.setInteger(MediaFormat.KEY_BIT_RATE, bitrate);
            f.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, CHUNK);
            codec.configure(f, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE);
            codec.start();
            return codec;
        } catch (Exception e) {
            if (codec != null) codec.release();
            throw new Server.Failure("unsupported", "no Opus encoder: " + e);
        }
    }

    private static byte[] next(Client c) throws InterruptedException {
        for (;;) {
            byte[] chunk = c.queue.poll(1, TimeUnit.SECONDS);
            if (chunk == END || c.stop) return null;
            if (chunk != null) return chunk;
        }
    }

    private static void pcm(Client c, OutputStream out, int rate, int channels) throws Exception {
        byte[] buf = new byte[CHUNK];
        for (byte[] chunk; (chunk = next(c)) != null;) {
            out.write(buf, 0, Pcm.convert(chunk, chunk.length, rate, channels, buf));
        }
    }

    private static void encode(Client c, OutputStream out, MediaCodec codec, int rate, int channels, int bitrate) throws Exception {
        byte[] pcm = new byte[CHUNK];
        byte[] packet = new byte[4096];
        byte[] head = null;
        boolean sent = false;
        long samples = 0;
        MediaCodec.BufferInfo info = new MediaCodec.BufferInfo();
        for (byte[] chunk; (chunk = next(c)) != null;) {
            int n = Pcm.convert(chunk, chunk.length, rate, channels, pcm);
            int idx = codec.dequeueInputBuffer(100_000);
            if (idx >= 0) {
                ByteBuffer bb = codec.getInputBuffer(idx);
                bb.clear();
                bb.put(pcm, 0, n);
                codec.queueInputBuffer(idx, 0, n, samples * 1_000_000L / rate, 0);
                samples += n / 2 / channels;
            }
            for (;;) {
                int o = codec.dequeueOutputBuffer(info, 0);
                if (o == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                    ByteBuffer csd = codec.getOutputFormat().getByteBuffer("csd-0");
                    if (head == null && csd != null) {
                        byte[] b = new byte[csd.remaining()];
                        csd.get(b);
                        head = Pcm.opusHead(b, b.length);
                    }
                    continue;
                }
                if (o < 0) break;
                ByteBuffer bb = codec.getOutputBuffer(o);
                int size = bb == null ? 0 : info.size;
                if (packet.length < size + 12) packet = new byte[size + 12];
                if (size > 0) {
                    bb.position(info.offset);
                    bb.limit(info.offset + size);
                    bb.get(packet, 12, size);
                }
                codec.releaseOutputBuffer(o, false);
                if ((info.flags & MediaCodec.BUFFER_FLAG_CODEC_CONFIG) != 0) {
                    if (head == null) {
                        byte[] cfg = new byte[size];
                        System.arraycopy(packet, 12, cfg, 0, size);
                        head = Pcm.opusHead(cfg, size);
                    }
                    continue;
                }
                if (size == 0) continue;
                if (!sent) {
                    if (head == null) head = Pcm.opusHead(channels, rate, 312);
                    Ops.reply(out, new JSONObject().put("ok", true).put("format", "opus").put("sampleRate", rate).put("channels", channels)
                            .put("bitrate", bitrate).put("framing", "length-pts").put("preSkip", Pcm.preSkip(head))
                            .put("opusHead", Base64.encodeToString(head, Base64.NO_WRAP)));
                    sent = true;
                }
                ByteBuffer hdr = ByteBuffer.wrap(packet, 0, 12);
                hdr.putInt(size);
                hdr.putLong(info.presentationTimeUs);
                out.write(packet, 0, size + 12);
            }
        }
    }

    private static void join(Client c) throws Server.Failure {
        synchronized (lock) {
            clients.add(c);
            if (capture != null && !capture.stop) return;
            if (capture != null) close(capture);
            try {
                capture = open(app);
                capture.thread.start();
                Log.i(App.TAG, "audio capture started");
            } catch (Exception e) {
                clients.remove(c);
                capture = null;
                Log.e(App.TAG, "audio: " + (e.getCause() != null ? e.getCause() : e));
                throw new Server.Failure("internal", "playback capture is unavailable");
            }
        }
    }

    private static void leave(Client c) {
        synchronized (lock) {
            clients.remove(c);
            if (!clients.isEmpty() && capture != null && !capture.stop) return;
            Capture cap = capture;
            capture = null;
            if (cap != null) close(cap);
        }
    }

    private static void close(Capture cap) {
        cap.stop = true;
        try {
            cap.record.stop();
        } catch (IllegalStateException ignored) {
        }
        try {
            cap.thread.join(2000);
        } catch (InterruptedException ignored) {
        }
        cap.record.release();
        try {
            Class<?> policyClass = Class.forName("android.media.audiopolicy.AudioPolicy");
            AudioManager.class.getMethod("unregisterAudioPolicy", policyClass).invoke(app.getSystemService(AudioManager.class), cap.policy);
        } catch (ReflectiveOperationException e) {
            Log.w(App.TAG, "audio: unregister: " + e);
        }
        Log.i(App.TAG, "audio capture stopped");
    }

    private static Capture open(Context c) throws Exception {
        AudioFormat format = new AudioFormat.Builder().setSampleRate(Pcm.RATE).setChannelMask(AudioFormat.CHANNEL_OUT_STEREO)
                .setEncoding(AudioFormat.ENCODING_PCM_16BIT).build();
        Class<?> attrsBuilder = Class.forName("android.media.AudioAttributes$Builder");
        Class<?> ruleBuilder = Class.forName("android.media.audiopolicy.AudioMixingRule$Builder");
        Object rule = ruleBuilder.getConstructor().newInstance();
        for (int usage : USAGES) {
            Object attrs = attrsBuilder.getConstructor().newInstance();
            try {
                attrsBuilder.getMethod("setUsage", int.class).invoke(attrs, usage);
            } catch (ReflectiveOperationException e) {
                continue;
            }
            attrs = attrsBuilder.getMethod("build").invoke(attrs);
            ruleBuilder.getMethod("addMixRule", int.class, Object.class).invoke(rule, RULE_MATCH_ATTRIBUTE_USAGE, attrs);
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
        AudioManager am = c.getSystemService(AudioManager.class);
        int res = (int) AudioManager.class.getMethod("registerAudioPolicy", policyClass).invoke(am, policy);
        if (res != 0) throw new IllegalStateException("registerAudioPolicy: " + res);
        AudioRecord record = null;
        try {
            record = (AudioRecord) policyClass.getMethod("createAudioRecordSink", mixClass).invoke(policy, mix);
            record.startRecording();
            if (record.getRecordingState() != AudioRecord.RECORDSTATE_RECORDING) throw new IllegalStateException("recording did not start");
            return new Capture(policy, record);
        } catch (Exception e) {
            if (record != null) record.release();
            AudioManager.class.getMethod("unregisterAudioPolicy", policyClass).invoke(am, policy);
            throw e;
        }
    }
}
