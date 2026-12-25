package app.popcan.device;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.util.Arrays;

public final class ScreenFramesTest {
    private static int failures;

    private static void check(String what, boolean ok) {
        if (!ok) {
            failures++;
            System.out.println("FAIL " + what);
        }
    }

    private static byte[] written(boolean lengths, byte[]... frames) throws IOException {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ScreenFrames f = new ScreenFrames(lengths);
        for (byte[] b : frames) {
            ByteBuffer in = ByteBuffer.allocateDirect(b.length + 5);
            in.position(3);
            in.put(b);
            in.position(3);
            in.limit(3 + b.length);
            f.write(out, in);
        }
        return out.toByteArray();
    }

    public static void main(String[] args) throws IOException {
        byte[] a = {0, 0, 0, 1, 0x67}, b = {0, 0, 1, 0x41, 9};
        check("raw", Arrays.equals(written(false, a, b), new byte[] {0, 0, 0, 1, 0x67, 0, 0, 1, 0x41, 9}));
        check("lengths", Arrays.equals(written(true, a, b), new byte[] {0, 0, 0, 5, 0, 0, 0, 1, 0x67, 0, 0, 0, 5, 0, 0, 1, 0x41, 9}));
        byte[] big = new byte[(1 << 16) + 1];
        Arrays.fill(big, (byte) 7);
        ByteBuffer got = ByteBuffer.wrap(written(true, a, big, b));
        got.position(9);
        check("big length", got.getInt() == big.length);
        byte[] back = new byte[big.length];
        got.get(back);
        check("big bytes", Arrays.equals(back, big));
        check("after big", got.getInt() == 5 && got.remaining() == 5);

        check("rate", ScreenFrames.bitRate(300_000, 4_000_000) == 300_000);
        for (Object v : new Object[] {null, "300000", 0, -1, 99_999, 100_000_001, 1L << 40, Double.NaN}) {
            check("refused " + v, ScreenFrames.bitRate(v, 4_000_000) == 4_000_000);
        }
        if (failures > 0) System.exit(1);
        System.out.println("ScreenFramesTest ok");
    }
}
