package app.popcan.device;

import java.util.stream.IntStream;

public final class StreamCountTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (got == null ? want != null : !got.equals(want)) {
            failures++;
            System.out.println("FAIL " + what + ": got " + got + ", want " + want);
        }
    }

    public static void main(String[] args) {
        check("the browser's own rate without a stream", StreamCount.browserFps(IntStream.empty()), 15);
        check("a slow stream slows the browser", StreamCount.browserFps(IntStream.of(10)), 10);
        check("the fastest stream counts", StreamCount.browserFps(IntStream.of(5, 12, 10)), 12);
        check("a fast stream speeds nothing up", StreamCount.browserFps(IntStream.of(10, 60)), 15);
        check("the slowest the browser goes", StreamCount.browserFps(IntStream.of(1)), 5);

        if (failures > 0) {
            System.out.println(failures + " failures");
            System.exit(1);
        }
        System.out.println("StreamCountTest ok");
    }
}
