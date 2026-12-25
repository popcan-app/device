package app.popcan.device;

public final class WaitLimitTest {
    private static int failures;

    private static void check(String what, long got, long want) {
        if (got != want) {
            failures++;
            System.err.println(what + ": got " + got + ", want " + want);
        }
    }

    /** How many looks a wait of limit ms takes, 100 ms apart, when each look takes as long as looks says, the last one repeated. */
    private static int looks(long limit, long... looks) {
        WaitLimit w = new WaitLimit(1000 + limit);
        long now = 1000;
        for (int n = 1; ; n++) {
            long start = now;
            now += looks[Math.min(n, looks.length) - 1];
            w.excuses(start, now);
            if (w.over(now)) return n;
            now += 100;
        }
    }

    public static void main(String[] args) {
        check("quick looks", looks(1000, 10), 11);
        check("no time at all", looks(0, 10), 1);
        check("one look without an answer", looks(5000, 5003, 10) > 40 ? 1 : 0, 1);
        check("one without an answer in a short wait", looks(300, 5003, 10) > 1 ? 1 : 0, 1);
        check("an app that never answers", looks(5000, 5003), 2);
        check("a slow look that was answered", looks(1000, 4000), 1);
        WaitLimit w = new WaitLimit(5000);
        check("the first is excused", w.excuses(0, 5000) ? 1 : 0, 1);
        check("the second is not", w.excuses(5100, 10100) ? 1 : 0, 0);
        if (failures > 0) System.exit(1);
        System.out.println("WaitLimitTest ok");
    }
}
