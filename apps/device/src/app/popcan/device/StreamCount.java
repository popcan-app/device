package app.popcan.device;

import java.util.function.Consumer;
import java.util.function.IntSupplier;

final class StreamCount {
    private StreamCount() {}

    static Runnable notice(IntSupplier count, Consumer<String> send) {
        return () -> send.accept("streams " + Math.max(0, count.getAsInt()) + "\n");
    }
}
