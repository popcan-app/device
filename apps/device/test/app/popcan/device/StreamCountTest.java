package app.popcan.device;

import java.util.ArrayList;
import java.util.List;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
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
        Set<String> streams = ConcurrentHashMap.newKeySet();
        List<String> sent = new ArrayList<>();
        streams.add("a");
        StreamCount.notice(streams::size, sent::add).run();
        check("one open stream", sent, List.of("streams 1\n"));

        streams.add("b");
        sent.clear();
        streams.remove("a");
        Runnable first = StreamCount.notice(streams::size, sent::add);
        streams.remove("b");
        Runnable second = StreamCount.notice(streams::size, sent::add);
        second.run();
        first.run();
        check("notices run out of order still end at the current count", sent.get(sent.size() - 1), "streams 0\n");
        check("every notice reports the count when it is sent", sent, List.of("streams 0\n", "streams 0\n"));

        sent.clear();
        StreamCount.notice(() -> -3, sent::add).run();
        check("a negative count is sent as none", sent, List.of("streams 0\n"));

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
