package app.popcan.device;

import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Rect;
import android.media.Image;
import android.media.MediaCodec;
import android.media.MediaCodecInfo;
import android.media.MediaFormat;
import android.net.LocalServerSocket;
import android.net.LocalSocket;
import android.os.Process;
import android.os.SystemClock;
import android.util.Base64;
import android.util.Log;
import java.io.BufferedInputStream;
import java.io.ByteArrayOutputStream;
import java.io.DataInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.concurrent.CopyOnWriteArrayList;
import org.json.JSONArray;
import org.json.JSONObject;

final class Camera {
    static final String HAL_SOCKET = "popcan.camera";
    static final String FEED_SOCKET = "popcan.camera.feed";
    private static final String[] NAMES = {"back", "front"};
    private static final int CAMERASERVER_UID = 1047;
    private static final int MAX_SIDE = 1920;
    private static final int MAX_FEED_SIDE = 4096;
    private static final int MAX_PAYLOAD = 16 << 20;
    private static final long STALE_MS = 2000;
    private static final long RESEND_MS = 500;

    static final class Frame {
        final int w, h;
        final byte[] i420;
        final long at = SystemClock.uptimeMillis();

        Frame(int w, int h, byte[] i420) {
            this.w = w;
            this.h = h;
            this.i420 = i420;
        }
    }

    private static final Object lock = new Object();
    private static final Frame[] images = new Frame[2];
    private static final Frame[] live = new Frame[2];
    private static final Object[] feeders = new Object[2];
    private static final List<Hal> hals = new CopyOnWriteArrayList<>();

    private Camera() {}

    static void start() {
        daemon("popcan-camera-hal", () -> serve(HAL_SOCKET, true));
        daemon("popcan-camera-feed", () -> serve(FEED_SOCKET, false));
    }

    static JSONObject image(JSONObject p) throws Exception {
        boolean[] which = cameras(p);
        byte[] data;
        try {
            data = Base64.decode(p.optString("data", ""), Base64.DEFAULT);
        } catch (IllegalArgumentException e) {
            throw new Server.Failure("bad_params", "data is not base64");
        }
        if (data.length == 0 || data.length > MAX_PAYLOAD) throw new Server.Failure("bad_params", "data: an image up to 16 MiB");
        Frame f = decodeImage(data);
        if (f == null) throw new Server.Failure("bad_params", "data is not an image Android can decode");
        synchronized (lock) {
            for (int i = 0; i < 2; i++) if (which[i]) images[i] = f;
            lock.notifyAll();
        }
        return new JSONObject().put("width", f.w).put("height", f.h);
    }

    static JSONObject clear(JSONObject p) throws Exception {
        boolean[] which = cameras(p);
        synchronized (lock) {
            for (int i = 0; i < 2; i++) if (which[i]) images[i] = null;
            lock.notifyAll();
        }
        return new JSONObject();
    }

    static JSONObject status() throws Exception {
        JSONArray out = new JSONArray();
        long now = SystemClock.uptimeMillis();
        synchronized (lock) {
            for (int i = 0; i < 2; i++) {
                JSONObject c = new JSONObject().put("camera", NAMES[i]);
                String source = live[i] != null && now - live[i].at < STALE_MS ? "stream" : images[i] != null ? "image" : "none";
                c.put("source", source);
                Hal open = null;
                for (Hal h : hals) if (h.camera == i) open = h;
                c.put("open", open != null);
                if (open != null) c.put("width", open.w).put("height", open.h).put("fps", open.fps);
                out.put(c);
            }
        }
        return new JSONObject().put("cameras", out);
    }

    private static boolean[] cameras(JSONObject p) throws Server.Failure {
        String c = p.optString("camera", "both");
        switch (c) {
            case "back":
                return new boolean[] {true, false};
            case "front":
                return new boolean[] {false, true};
            case "both":
                return new boolean[] {true, true};
            default:
                throw new Server.Failure("bad_params", "camera: back, front or both");
        }
    }

    private static void daemon(String name, Runnable r) {
        Thread t = new Thread(r, name);
        t.setDaemon(true);
        t.start();
    }

    private static void serve(String name, boolean hal) {
        LocalServerSocket server = Sockets.listen(name);
        for (;;) {
            try {
                LocalSocket s = server.accept();
                int uid = s.getPeerCredentials().getUid();
                boolean allowed = hal ? uid == CAMERASERVER_UID || uid == 0
                        : uid == 0 || uid == Process.SHELL_UID || uid == Process.SYSTEM_UID;
                if (!allowed) {
                    s.close();
                    continue;
                }
                daemon(hal ? "popcan-camera-out" : "popcan-camera-in", () -> {
                    if (hal) new Hal(s).run();
                    else feed(s);
                });
            } catch (IOException e) {
                Log.w(App.TAG, "accept @" + name, e);
            }
        }
    }

    private static Frame current(int i, long now) {
        Frame l = live[i];
        if (l != null && now - l.at < STALE_MS) return l;
        return images[i];
    }

    private static final class Hal {
        final LocalSocket socket;
        int camera, w, h, fps;
        volatile boolean closed;

        Hal(LocalSocket socket) {
            this.socket = socket;
        }

        void run() {
            try {
                InputStream in = socket.getInputStream();
                String[] hello = line(in).trim().split(" ");
                if (hello.length != 4) return;
                camera = hello[0].equals("front") ? 1 : 0;
                w = Integer.parseInt(hello[1]);
                h = Integer.parseInt(hello[2]);
                fps = Integer.parseInt(hello[3]);
                hals.add(this);
                Server.emit("camera.opened", new JSONObject().put("camera", NAMES[camera]).put("width", w).put("height", h).put("fps", fps));
                daemon("popcan-camera-watch", () -> {
                    try {
                        while (in.read() >= 0) {}
                    } catch (IOException ignored) {
                    }
                    closed = true;
                    synchronized (lock) {
                        lock.notifyAll();
                    }
                });
                write(socket.getOutputStream());
            } catch (Exception e) {
                Log.d(App.TAG, "camera hal: " + e);
            } finally {
                closed = true;
                if (hals.remove(this)) {
                    try {
                        Server.emit("camera.closed", new JSONObject().put("camera", NAMES[camera]));
                    } catch (Exception ignored) {
                    }
                }
                try {
                    socket.close();
                } catch (IOException ignored) {
                }
            }
        }

        private void write(OutputStream out) throws IOException, InterruptedException {
            Frame sent = null;
            long sentAt = 0;
            byte[] hdr = new byte[8];
            while (!closed) {
                Frame f;
                synchronized (lock) {
                    long now = SystemClock.uptimeMillis();
                    f = current(camera, now);
                    if (f == null || (f == sent && now - sentAt < RESEND_MS)) {
                        lock.wait(f == null ? RESEND_MS : RESEND_MS - (now - sentAt));
                        continue;
                    }
                }
                le(hdr, 0, f.w);
                le(hdr, 4, f.h);
                out.write(hdr);
                out.write(f.i420);
                out.flush();
                sent = f;
                sentAt = SystemClock.uptimeMillis();
            }
        }
    }

    private static void feed(LocalSocket s) {
        Object me = new Object();
        boolean[] which = null;
        MediaCodec codec = null;
        try {
            DataInputStream in = new DataInputStream(new BufferedInputStream(s.getInputStream(), 1 << 16));
            JSONObject hdr = new JSONObject(line(in));
            which = cameras(hdr);
            String format = hdr.optString("format", "jpeg");
            int w = hdr.optInt("width", 0), h = hdr.optInt("height", 0);
            if (format.equals("i420") && (w < 2 || h < 2 || w > MAX_FEED_SIDE || h > MAX_FEED_SIDE || w % 2 != 0 || h % 2 != 0)) {
                throw new Server.Failure("bad_params", "i420 needs an even width and height up to " + MAX_FEED_SIDE);
            }
            if (format.equals("h264")) codec = decoder(w, h);
            else if (!format.equals("jpeg") && !format.equals("i420")) throw new Server.Failure("bad_params", "format: jpeg, i420 or h264");
            synchronized (lock) {
                for (int i = 0; i < 2; i++) if (which[i]) feeders[i] = me;
            }
            s.getOutputStream().write("{\"ok\":true}\n".getBytes(StandardCharsets.UTF_8));
            long pts = 0;
            for (;;) {
                int n = in.readInt();
                if (n < 0 || n > MAX_PAYLOAD) throw new IOException("frame of " + n + " bytes");
                byte[] payload = new byte[n];
                in.readFully(payload);
                if (format.equals("jpeg")) {
                    publish(me, which, decodeImage(payload));
                } else if (format.equals("i420")) {
                    if (n != w * h * 3 / 2) throw new IOException("i420 frame of " + n + " bytes, want " + (w * h * 3 / 2));
                    publish(me, which, new Frame(w, h, payload));
                } else {
                    decode(codec, payload, pts, me, which);
                    pts += 33333;
                }
            }
        } catch (Server.Failure e) {
            reply(s, e.getMessage());
        } catch (Exception e) {
            Log.d(App.TAG, "camera feed: " + e);
            if (which == null) reply(s, String.valueOf(e.getMessage()));
        } finally {
            if (codec != null) codec.release();
            synchronized (lock) {
                for (int i = 0; i < 2; i++) {
                    if (feeders[i] == me) {
                        feeders[i] = null;
                        live[i] = null;
                    }
                }
                lock.notifyAll();
            }
            try {
                s.close();
            } catch (IOException ignored) {
            }
        }
    }

    private static void reply(LocalSocket s, String error) {
        try {
            JSONObject r = new JSONObject().put("ok", false).put("error", error);
            s.getOutputStream().write((r + "\n").getBytes(StandardCharsets.UTF_8));
        } catch (Exception ignored) {
        }
    }

    private static void publish(Object me, boolean[] which, Frame f) {
        if (f == null) return;
        synchronized (lock) {
            for (int i = 0; i < 2; i++) if (which[i] && feeders[i] == me) live[i] = f;
            lock.notifyAll();
        }
    }

    private static MediaCodec decoder(int w, int h) throws IOException {
        MediaCodec c = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_VIDEO_AVC);
        MediaFormat f = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, w > 0 ? w : 1280, h > 0 ? h : 720);
        f.setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible);
        c.configure(f, null, null, 0);
        c.start();
        return c;
    }

    private static void decode(MediaCodec c, byte[] au, long pts, Object me, boolean[] which) {
        int in = c.dequeueInputBuffer(200_000);
        if (in >= 0) {
            ByteBuffer b = c.getInputBuffer(in);
            b.clear();
            int n = Math.min(au.length, b.remaining());
            b.put(au, 0, n);
            c.queueInputBuffer(in, 0, n, pts, 0);
        }
        MediaCodec.BufferInfo info = new MediaCodec.BufferInfo();
        for (;;) {
            int out = c.dequeueOutputBuffer(info, 0);
            if (out == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED || out == MediaCodec.INFO_OUTPUT_BUFFERS_CHANGED) continue;
            if (out < 0) return;
            Image img = c.getOutputImage(out);
            if (img != null) {
                publish(me, which, fromImage(img));
                img.close();
            }
            c.releaseOutputBuffer(out, false);
        }
    }

    static Frame fromImage(Image img) {
        Rect crop = img.getCropRect();
        int w = crop.width() & ~1, h = crop.height() & ~1;
        if (w < 2 || h < 2) return null;
        byte[] out = new byte[w * h * 3 / 2];
        Image.Plane[] p = img.getPlanes();
        copy(p[0], crop.left, crop.top, w, h, out, 0);
        copy(p[1], crop.left / 2, crop.top / 2, w / 2, h / 2, out, w * h);
        copy(p[2], crop.left / 2, crop.top / 2, w / 2, h / 2, out, w * h + (w / 2) * (h / 2));
        return new Frame(w, h, out);
    }

    private static void copy(Image.Plane p, int x0, int y0, int w, int h, byte[] out, int off) {
        ByteBuffer b = p.getBuffer();
        int rs = p.getRowStride(), ps = p.getPixelStride();
        byte[] row = new byte[rs];
        for (int y = 0; y < h; y++) {
            int start = (y0 + y) * rs + x0 * ps;
            int len = Math.min(rs, b.limit() - start);
            if (len <= 0) return;
            b.position(start);
            b.get(row, 0, len);
            if (ps == 1) {
                System.arraycopy(row, 0, out, off + y * w, Math.min(w, len));
            } else {
                for (int x = 0; x < w && x * ps < len; x++) out[off + y * w + x] = row[x * ps];
            }
        }
    }

    static Frame decodeImage(byte[] data) {
        BitmapFactory.Options o = new BitmapFactory.Options();
        o.inPreferredConfig = Bitmap.Config.ARGB_8888;
        Bitmap b = BitmapFactory.decodeByteArray(data, 0, data.length, o);
        return b == null ? null : fromBitmap(b);
    }

    static Frame fromBitmap(Bitmap b) {
        Bitmap scaled = null;
        int tw, th;
        int[] px;
        try {
            int w = b.getWidth(), h = b.getHeight();
            float s = Math.min(1f, (float) MAX_SIDE / Math.max(w, h));
            tw = Math.max(2, Math.round(w * s)) & ~1;
            th = Math.max(2, Math.round(h * s)) & ~1;
            scaled = (tw != w || th != h) ? Bitmap.createScaledBitmap(b, tw, th, true) : b;
            px = new int[tw * th];
            scaled.getPixels(px, 0, tw, 0, 0, tw, th);
        } finally {
            if (scaled != null && scaled != b) scaled.recycle();
            b.recycle();
        }
        byte[] out = new byte[tw * th * 3 / 2];
        int u = tw * th, v = u + (tw / 2) * (th / 2);
        for (int y = 0; y < th; y++) {
            for (int x = 0; x < tw; x++) {
                int c = px[y * tw + x], r = (c >> 16) & 0xff, g = (c >> 8) & 0xff, bl = c & 0xff;
                out[y * tw + x] = (byte) (((66 * r + 129 * g + 25 * bl + 128) >> 8) + 16);
                if ((x & 1) == 0 && (y & 1) == 0) {
                    int i = (y / 2) * (tw / 2) + x / 2;
                    out[u + i] = (byte) (((-38 * r - 74 * g + 112 * bl + 128) >> 8) + 128);
                    out[v + i] = (byte) (((112 * r - 94 * g - 18 * bl + 128) >> 8) + 128);
                }
            }
        }
        return new Frame(tw, th, out);
    }

    static String line(InputStream in) throws IOException {
        ByteArrayOutputStream b = new ByteArrayOutputStream();
        for (int c; (c = in.read()) != '\n';) {
            if (c < 0) throw new IOException("closed before a line");
            if (b.size() > 4096) throw new IOException("line too long");
            b.write(c);
        }
        return b.toString(StandardCharsets.UTF_8.name());
    }

    private static void le(byte[] b, int off, int v) {
        b[off] = (byte) v;
        b[off + 1] = (byte) (v >> 8);
        b[off + 2] = (byte) (v >> 16);
        b[off + 3] = (byte) (v >> 24);
    }
}
