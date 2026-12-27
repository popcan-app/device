package app.popcan.device;

import java.util.function.Consumer;
import java.util.function.Supplier;
import java.util.stream.Collectors;
import java.util.stream.IntStream;

/** What the system app and the hardware composer say to each other about displays that are watched or boosted. */
final class ActiveDisplays {
    private static final String ALL = "*", NONE = "-";

    private ActiveDisplays() {}

    static String boost(int display) {
        return "boost " + (display < 0 ? ALL : display) + "\n";
    }

    static Runnable notice(Supplier<IntStream> displays, Consumer<String> send) {
        return () -> {
            String ids = displays.get().sorted().distinct().mapToObj(Integer::toString).collect(Collectors.joining(","));
            send.accept("streams " + (ids.isEmpty() ? NONE : ids) + "\n");
        };
    }

    /** Whether the display, or every one when it is negative, is in the composer's list. */
    static boolean has(String list, int display) {
        if (list.equals(ALL)) return true;
        String id = Integer.toString(display);
        if (display >= 0) for (String s : list.split(",")) if (s.equals(id)) return true;
        return false;
    }
}
