package app.popcan.device;

import android.hardware.display.DisplayManager;
import android.hardware.display.VirtualDisplay;
import android.media.MediaCodec;
import android.media.MediaCodecInfo;
import android.media.MediaFormat;
import android.net.LocalSocket;
import android.os.Bundle;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.SystemClock;
import android.os.SystemProperties;
import android.util.DisplayMetrics;
import android.util.Log;
import android.view.Display;
import android.view.Surface;
import java.io.BufferedInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.ByteBuffer;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import org.json.JSONArray;
import org.json.JSONObject;

final class Screen {
    static final String SOCKET = "popcan.screen";
    static final int MAX_STREAMS = 8;
    private static final String MIME = "video/avc";
    private static App app;
    private static Handler events;
    private static int browserFps;
    private static final Set<Stream> streams = ConcurrentHashMap.newKeySet();
    private static final Set<Integer> mirrors = ConcurrentHashMap.newKeySet();

    private static final class Stream {
        final int display;
        final int maxSize, maxFps, iframe;
        final boolean lengths;
        final long since = System.currentTimeMillis();
        volatile boolean keyframe, restart, stop;
        volatile int width, height, bitRate;
        volatile long frames, bytes;
        volatile MediaCodec codec;

        Stream(int display, int maxSize, int bitRate, int maxFps, int iframe, boolean lengths) {
            this.display = display;
            this.maxSize = maxSize;
            this.bitRate = bitRate;
            this.maxFps = maxFps;
            this.iframe = iframe;
            this.lengths = lengths;
        }
    }

    private Screen() {}

    static void start(App a) {
        app = a;
        HandlerThread t = new HandlerThread("popcan-screen-events");
        t.start();
        events = new Handler(t.getLooper());
        streamsChanged();
        Ops.serve(SOCKET, MAX_STREAMS, Screen::session);
    }

    private static void streamsChanged() {
        Hwc.streams(() -> streams.stream().mapToInt(s -> s.display));
        events.post(Screen::paceBrowser);
    }

    private static void paceBrowser() {
        int fps = StreamCount.browserFps(streams.stream().mapToInt(s -> s.maxFps));
        if (fps == browserFps) return;
        try {
            SystemProperties.set("debug.popcan.browser.fps", Integer.toString(fps));
            browserFps = fps;
        } catch (RuntimeException e) {
            Log.w(App.TAG, "browser fps: " + e);
        }
    }

    static boolean mirrors(int display) {
        return mirrors.contains(display);
    }

    static JSONObject keyframe(JSONObject p) throws Exception {
        int id = p.optInt("display", 0);
        int n = 0;
        for (Stream s : streams) {
            if (s.display == id) {
                s.keyframe = true;
                n++;
            }
        }
        return new JSONObject().put("display", id).put("streams", n);
    }

    static JSONObject list() throws Exception {
        JSONArray a = new JSONArray();
        for (Stream s : streams) {
            a.put(new JSONObject().put("display", s.display).put("width", s.width).put("height", s.height).put("bitRate", s.bitRate)
                    .put("maxFps", s.maxFps).put("frames", s.frames).put("bytes", s.bytes).put("since", s.since));
        }
        return new JSONObject().put("streams", a);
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
        Stream st = null;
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
            if (h.has("codec") && !"h264".equals(h.optString("codec"))) throw new Server.Failure("bad_params", "codec must be h264");
            if (h.has("framing") && !"length".equals(h.optString("framing"))) throw new Server.Failure("bad_params", "framing must be length");
            int id = range(h, "display", 0, 0, Integer.MAX_VALUE);
            DisplayManager dm = app.getSystemService(DisplayManager.class);
            if (!Displays.exists(app, id)) throw new Server.Failure("not_found", "no display " + id);
            st = new Stream(id, range(h, "maxSize", 0, 0, 4096), range(h, "bitRate", 8_000_000, ScreenFrames.MIN_BIT_RATE, ScreenFrames.MAX_BIT_RATE),
                    range(h, "maxFps", 30, 1, 120), range(h, "iFrameInterval", 10, 1, 3600), h.has("framing"));
            streams.add(st);
            streamsChanged();
            sock.setSoTimeout(0);
            Stream s = st;
            Thread reader = new Thread(() -> control(in, s), "popcan-screen-control");
            reader.setDaemon(true);
            reader.start();
            DisplayManager.DisplayListener l = new DisplayManager.DisplayListener() {
                @Override
                public void onDisplayAdded(int d) {}

                @Override
                public void onDisplayRemoved(int d) {
                    if (d == s.display) s.stop = true;
                }

                @Override
                public void onDisplayChanged(int d) {
                    if (d != s.display) return;
                    int[] size = size(s);
                    if (size != null && (size[0] != s.width || size[1] != s.height)) s.restart = true;
                }
            };
            dm.registerDisplayListener(l, events);
            try {
                run(s, out);
            } finally {
                dm.unregisterDisplayListener(l);
            }
        } catch (Server.Failure f) {
            if (out != null) {
                try {
                    Ops.reply(out, Ops.refusal(f.code, f.getMessage()));
                } catch (IOException ignored) {
                }
            }
        } catch (Exception e) {
            Log.d(App.TAG, "screen: " + e);
        } finally {
            if (st != null) {
                st.stop = true;
                streams.remove(st);
                streamsChanged();
            }
        }
    }

    private static void control(InputStream in, Stream s) {
        try {
            while (!s.stop) {
                String line = DataHelper.line(in, 4096);
                try {
                    JSONObject o = new JSONObject(line);
                    if (o.optBoolean("keyframe", false)) s.keyframe = true;
                    s.bitRate = ScreenFrames.bitRate(o.opt("bitRate"), s.bitRate);
                } catch (org.json.JSONException ignored) {
                }
            }
        } catch (IOException e) {
            s.stop = true;
        }
    }

    private static int[] size(Stream s) {
        Display d = app.getSystemService(DisplayManager.class).getDisplay(s.display);
        if (d == null) return null;
        DisplayMetrics m = new DisplayMetrics();
        d.getRealMetrics(m);
        int w = m.widthPixels, h = m.heightPixels;
        if (s.maxSize > 0 && Math.max(w, h) > s.maxSize) {
            double k = (double) s.maxSize / Math.max(w, h);
            w = (int) Math.round(w * k);
            h = (int) Math.round(h * k);
        }
        return new int[] {w, h};
    }

    private static VirtualDisplay mirror(int display, int w, int h, Surface surface) throws Exception {
        try {
            return (VirtualDisplay) DisplayManager.class.getMethod("createVirtualDisplay", String.class, int.class, int.class, int.class, Surface.class)
                    .invoke(null, "popcan-screen", w, h, display, surface);
        } catch (ReflectiveOperationException e) {
            if (display != 0) throw e;
            DisplayManager dm = app.getSystemService(DisplayManager.class);
            return dm.createVirtualDisplay("popcan-screen", w, h, 160, surface, DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR);
        }
    }

    private static void run(Stream s, OutputStream out) throws Exception {
        boolean first = true;
        MediaCodec.BufferInfo info = new MediaCodec.BufferInfo();
        StillKeyframe still = new StillKeyframe();
        ScreenFrames frames = new ScreenFrames(s.lengths);
        while (!s.stop) {
            int[] want = size(s);
            if (want == null) return;
            s.restart = false;
            int bitRate = s.bitRate;
            MediaCodec codec = MediaCodec.createEncoderByType(MIME);
            Surface surface = null;
            VirtualDisplay vd = null;
            try {
                int[] wh = FrameSize.fit(want[0], want[1],
                        codec.getCodecInfo().getCapabilitiesForType(MIME).getVideoCapabilities()::isSizeSupported);
                if (wh == null) throw new Server.Failure("rejected", "the encoder takes no size that fits display " + s.display);
                MediaFormat f = MediaFormat.createVideoFormat(MIME, wh[0], wh[1]);
                f.setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface);
                f.setInteger(MediaFormat.KEY_BIT_RATE, bitRate);
                f.setInteger(MediaFormat.KEY_FRAME_RATE, Math.min(s.maxFps, 30));
                f.setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, s.iframe);
                f.setFloat(MediaFormat.KEY_MAX_FPS_TO_ENCODER, s.maxFps);
                f.setInteger(MediaFormat.KEY_PRIORITY, 0);
                f.setInteger(MediaFormat.KEY_PROFILE, MediaCodecInfo.CodecProfileLevel.AVCProfileBaseline);
                codec.configure(f, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE);
                surface = codec.createInputSurface();
                codec.start();
                s.codec = codec;
                s.width = want[0];
                s.height = want[1];
                vd = mirror(s.display, wh[0], wh[1], surface);
                if (vd == null) throw new Server.Failure("rejected", "display " + s.display + " can't be mirrored");
                mirrors.add(vd.getDisplay().getDisplayId());
                if (first) {
                    JSONObject head = new JSONObject().put("ok", true).put("width", wh[0]).put("height", wh[1]).put("codec", "h264")
                            .put("format", "annexb").put("display", s.display);
                    if (s.lengths) head.put("framing", "length");
                    Ops.reply(out, head);
                    first = false;
                }
                still.encoderStarted();
                while (!s.stop && !s.restart) {
                    if (s.keyframe) {
                        s.keyframe = false;
                        Bundle b = new Bundle();
                        b.putInt(MediaCodec.PARAMETER_KEY_REQUEST_SYNC_FRAME, 0);
                        codec.setParameters(b);
                        still.asked(SystemClock.uptimeMillis());
                    }
                    if (s.bitRate != bitRate) {
                        bitRate = s.bitRate;
                        Bundle b = new Bundle();
                        b.putInt(MediaCodec.PARAMETER_KEY_VIDEO_BITRATE, bitRate);
                        codec.setParameters(b);
                    }
                    if (still.restart(SystemClock.uptimeMillis())) break;
                    int idx = codec.dequeueOutputBuffer(info, 100_000);
                    if (idx < 0) continue;
                    ByteBuffer bb = codec.getOutputBuffer(idx);
                    if (bb != null && info.size > 0) {
                        bb.position(info.offset);
                        bb.limit(info.offset + info.size);
                        frames.write(out, bb);
                        s.bytes += info.size;
                        if ((info.flags & MediaCodec.BUFFER_FLAG_CODEC_CONFIG) == 0) {
                            s.frames++;
                            still.frame(SystemClock.uptimeMillis(), (info.flags & MediaCodec.BUFFER_FLAG_KEY_FRAME) != 0);
                        }
                    }
                    codec.releaseOutputBuffer(idx, false);
                    if ((info.flags & MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) return;
                }
                out.flush();
            } finally {
                s.codec = null;
                if (vd != null) {
                    mirrors.remove(vd.getDisplay().getDisplayId());
                    vd.release();
                }
                try {
                    codec.stop();
                } catch (IllegalStateException ignored) {
                }
                codec.release();
                if (surface != null) surface.release();
            }
            if (s.restart) SystemClock.sleep(50);
        }
    }
}
