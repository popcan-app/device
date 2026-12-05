package app.popcan.device;

import java.util.Arrays;

public final class PcmTest {
    private static int failures;

    public static void main(String[] args) {
        byte[] in = stereo(new int[] {100, -100, 300, 100, -32768, -32768, 32767, 32767});
        byte[] out = new byte[in.length];
        check("48k stereo copies", Arrays.toString(Arrays.copyOf(out, Pcm.convert(in, in.length, 48000, 2, out))), Arrays.toString(in));
        check("48k mono averages", samples(out, Pcm.convert(in, in.length, 48000, 1, out)), "[0, 200, -32768, 32767]");
        check("24k stereo decimates", samples(out, Pcm.convert(in, in.length, 24000, 2, out)), "[200, 0, 0, 0]");
        check("24k mono", samples(out, Pcm.convert(in, in.length, 24000, 1, out)), "[100, 0]");
        check("partial frames dropped", Pcm.convert(in, 6, 48000, 2, out), 4);
        check("8k needs 6 frames", Pcm.convert(in, in.length, 8000, 2, out), 0);
        check("rates", Pcm.validRate(16000) && Pcm.validRate(48000) && !Pcm.validRate(44100) && !Pcm.validRate(0), true);

        byte[] head = Pcm.opusHead(2, 48000, 312);
        check("head length", head.length, 19);
        check("head pre-skip", Pcm.preSkip(head), 312);
        check("head rate", (head[12] & 0xff) | (head[13] & 0xff) << 8 | (head[14] & 0xff) << 16, 48000);
        byte[] csd = new byte[64];
        byte[] marker = "AOPUSHDR".getBytes();
        System.arraycopy(marker, 0, csd, 0, 8);
        csd[8] = 19;
        System.arraycopy(head, 0, csd, 16, 19);
        check("head found after marker", Arrays.toString(Pcm.opusHead(csd, csd.length)), Arrays.toString(head));
        check("head found bare", Arrays.toString(Pcm.opusHead(head, head.length)), Arrays.toString(head));
        check("truncated head", Pcm.opusHead(csd, 30) == null, true);
        check("no head", Pcm.opusHead(new byte[40], 40) == null, true);

        if (failures > 0) {
            System.err.println(failures + " failures");
            System.exit(1);
        }
    }

    private static byte[] stereo(int[] v) {
        byte[] b = new byte[v.length * 2];
        for (int i = 0; i < v.length; i++) {
            b[2 * i] = (byte) v[i];
            b[2 * i + 1] = (byte) (v[i] >> 8);
        }
        return b;
    }

    private static String samples(byte[] b, int len) {
        int[] s = new int[len / 2];
        for (int i = 0; i < s.length; i++) s[i] = (short) ((b[2 * i] & 0xff) | (b[2 * i + 1] << 8));
        return Arrays.toString(s);
    }

    private static void check(String name, Object got, Object want) {
        if (!want.equals(got)) {
            failures++;
            System.err.println(name + ": got [" + got + "], want [" + want + "]");
        }
    }
}
