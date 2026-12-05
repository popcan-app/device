package app.popcan.device;

import java.nio.charset.StandardCharsets;

final class Pcm {
    static final int RATE = 48000;
    static final int[] RATES = {8000, 12000, 16000, 24000, 48000};
    private static final byte[] OPUS_HEAD = "OpusHead".getBytes(StandardCharsets.US_ASCII);

    private Pcm() {}

    static boolean validRate(int rate) {
        for (int r : RATES) {
            if (r == rate) return true;
        }
        return false;
    }

    static int convert(byte[] in, int len, int rate, int channels, byte[] out) {
        int step = RATE / rate;
        int frames = len / 4 / step;
        int o = 0;
        for (int f = 0; f < frames; f++) {
            int l = 0, r = 0;
            for (int k = 0; k < step; k++) {
                int i = (f * step + k) * 4;
                l += (short) ((in[i] & 0xff) | (in[i + 1] << 8));
                r += (short) ((in[i + 2] & 0xff) | (in[i + 3] << 8));
            }
            if (channels == 1) {
                o = put(out, o, (l + r) / (2 * step));
            } else {
                o = put(out, o, l / step);
                o = put(out, o, r / step);
            }
        }
        return o;
    }

    private static int put(byte[] out, int o, int v) {
        out[o] = (byte) v;
        out[o + 1] = (byte) (v >> 8);
        return o + 2;
    }

    static byte[] opusHead(byte[] config, int len) {
        outer:
        for (int i = 0; i + 19 <= len; i++) {
            for (int j = 0; j < OPUS_HEAD.length; j++) {
                if (config[i + j] != OPUS_HEAD[j]) continue outer;
            }
            byte[] h = new byte[19];
            System.arraycopy(config, i, h, 0, 19);
            return h;
        }
        return null;
    }

    static byte[] opusHead(int channels, int rate, int preSkip) {
        byte[] h = new byte[19];
        System.arraycopy(OPUS_HEAD, 0, h, 0, 8);
        h[8] = 1;
        h[9] = (byte) channels;
        h[10] = (byte) preSkip;
        h[11] = (byte) (preSkip >> 8);
        h[12] = (byte) rate;
        h[13] = (byte) (rate >> 8);
        h[14] = (byte) (rate >> 16);
        h[15] = (byte) (rate >> 24);
        return h;
    }

    static int preSkip(byte[] head) {
        return (head[10] & 0xff) | (head[11] & 0xff) << 8;
    }
}
