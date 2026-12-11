package app.popcan.device;

import java.util.Arrays;

public final class FrameSizeTest {
    private static int failures;

    private static void check(int w, int h, int longest, int wantW, int wantH) {
        int[] got = FrameSize.fit(w, h, (a, b) -> Math.max(a, b) <= longest && ((a + 15) / 16) * ((b + 15) / 16) <= 8192);
        if (got == null || got[0] != wantW || got[1] != wantH) {
            failures++;
            System.out.println("FAIL " + w + "x" + h + ": got " + Arrays.toString(got) + ", want " + wantW + "x" + wantH);
        }
    }

    public static void main(String[] args) {
        check(1080, 2400, 2048, 904, 2008);
        check(2400, 1080, 2048, 2008, 904);
        check(1080, 2400, 4096, 936, 2080);
        check(576, 1280, 2048, 576, 1280);
        check(720, 1280, 2048, 720, 1280);
        check(1600, 2560, 2048, 1120, 1792);
        check(1081, 2402, 2048, 904, 2008);
        check(800, 800, 2048, 800, 800);
        check(10, 10, 2048, 16, 16);
        if (FrameSize.fit(1080, 2400, (a, b) -> false) != null) failures++;
        if (failures > 0) System.exit(1);
        System.out.println("FrameSize ok");
    }
}
