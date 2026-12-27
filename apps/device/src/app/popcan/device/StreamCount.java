package app.popcan.device;

import java.util.function.Consumer;
import java.util.function.IntSupplier;
import java.util.stream.IntStream;

final class StreamCount {
    private static final int BROWSER_FPS = 15;
    private static final int BROWSER_MIN_FPS = 5;

    private StreamCount() {}

    static int browserFps(IntStream maxFps) {
        return Math.max(BROWSER_MIN_FPS, Math.min(maxFps.max().orElse(BROWSER_FPS), BROWSER_FPS));
    }

    static Runnable notice(IntSupplier count, Consumer<String> send) {
        return () -> send.accept("streams " + Math.max(0, count.getAsInt()) + "\n");
    }
}
