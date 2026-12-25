package app.popcan.device;

public final class CacheAgeTest {
    private static int failures;

    private static void check(String what, long got, long want) {
        if (got != want) {
            failures++;
            System.err.println(what + ": got " + got + ", want " + want);
        }
    }

    /** A wait of a minute, 100 ms between looks, on a screen that takes full ms to read and 10 ms from the cache. */
    private static final class Wait {
        long late = -1, oldest, reading;

        Wait(long full, long drawn) {
            CacheAge a = new CacheAge();
            boolean filled = false, text = false;
            long emptied = 0;
            for (long now = 0; now < 60000; now += 100) {
                long start = now;
                if (a.old(0, now)) {
                    a.emptied(now);
                    emptied = now;
                    filled = false;
                }
                oldest = Math.max(oldest, now - emptied);
                if (!filled) {
                    text = now >= drawn;
                    reading += full;
                }
                now += filled ? 10 : full;
                filled = true;
                a.read(0, start, now);
                if (text && late < 0) late = now - drawn;
            }
        }
    }

    private static long limitAfter(long full) {
        CacheAge a = new CacheAge();
        a.emptied(10000);
        a.read(0, 10000, 10000 + full);
        return a.limit(0);
    }

    public static void main(String[] args) {
        CacheAge a = new CacheAge();
        check("the first read", a.old(0, 0) ? 1 : 0, 1);
        a.emptied(1000);
        check("right after", a.old(0, 1000) ? 1 : 0, 0);
        check("just before the limit", a.old(0, 1999) ? 1 : 0, 0);
        check("at the limit", a.old(0, 2000) ? 1 : 0, 1);

        check("a quick screen", limitAfter(20), 1000);
        check("a third of a second", limitAfter(333), 1000);
        check("half a second", limitAfter(500), 1500);
        check("a large screen", limitAfter(1500), 4500);
        check("a huge screen", limitAfter(4000), 5000);

        a = new CacheAge();
        a.emptied(10000);
        a.read(0, 10000, 10600);
        a.read(0, 10700, 10710);
        check("a read from the cache says nothing", a.limit(0), 1800);
        check("another display", a.limit(7), 1000);
        a.emptied(12000);
        check("emptying forgets no cost", a.limit(0), 1800);
        a.read(0, 12000, 12050);
        check("a screen that became small", a.limit(0), 1000);
        a.emptied(20000);
        a.read(0, 17000, 20500);
        check("the cache was emptied during the read", a.limit(0), 1500);
        for (int d = 1; d < 1000; d++) a.read(d, 20000, 21000);
        check("displays that came and went", a.limit(999), 3000);

        for (long full : new long[] {20, 300, 900, 1500, 4000}) {
            long late = 0, oldest = 0, limit = limitAfter(full);
            for (long drawn = 8001; drawn < 16000; drawn += 97) {
                Wait w = new Wait(full, drawn);
                late = Math.max(late, w.late < 0 ? 60000 : w.late);
                oldest = Math.max(oldest, w.oldest);
            }
            check(full + " ms: a look starts from something older than the limit", oldest > limit ? oldest : 0, 0);
            check(full + " ms: a silent screen is seen late", late > limit + 110 + full + Math.max(0, full - 110) ? late : 0, 0);
            long share = new Wait(full, 8001).reading / 600;
            check(full + " ms: too much time is spent on reads", share > (full > 1666 ? 100 * full / CacheAge.MAX_MS + 1 : 36) ? share : 0, 0);
        }
        if (failures > 0) System.exit(1);
        System.out.println("CacheAgeTest ok");
    }
}
