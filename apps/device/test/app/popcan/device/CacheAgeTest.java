package app.popcan.device;

public final class CacheAgeTest {
    private static int failures;

    private static void check(String what, long got, long want) {
        if (got != want) {
            failures++;
            System.err.println(what + ": got " + got + ", want " + want);
        }
    }

    /** A screen that shows its text at drawn and tells nobody, read every step ms: how long until a read has the text. */
    private static long behind(long drawn, long step) {
        CacheAge a = new CacheAge();
        boolean filled = false, text = false;
        for (long now = 0; now < 60000; now += step) {
            if (a.old(now)) {
                a.emptied(now);
                filled = false;
            }
            if (!filled) text = now >= drawn;
            filled = true;
            if (text) return now - drawn;
        }
        return 60000;
    }

    public static void main(String[] args) {
        CacheAge a = new CacheAge();
        check("the first read", a.old(0) ? 1 : 0, 1);
        a.emptied(1000);
        check("right after", a.old(1000) ? 1 : 0, 0);
        check("just before the limit", a.old(999 + CacheAge.MAX_MS) ? 1 : 0, 0);
        check("at the limit", a.old(1000 + CacheAge.MAX_MS) ? 1 : 0, 1);
        long worst = 0;
        for (long drawn = 1; drawn < 2000; drawn += 7) worst = Math.max(worst, behind(drawn, 100));
        check("a silent screen is late by more than " + CacheAge.MAX_MS, worst > CacheAge.MAX_MS ? worst : 0, 0);
        check("a slow reader sees it at once", behind(1500, 1000), 500);
        if (failures > 0) System.exit(1);
        System.out.println("CacheAgeTest ok");
    }
}
