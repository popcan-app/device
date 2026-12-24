package app.popcan.device;

public final class EmptyPageTest {
    private static int failures;

    private static void check(String what, long got, long want) {
        if (got != want) {
            failures++;
            System.err.println(what + ": got " + got + ", want " + want);
        }
    }

    private static long looks(EmptyPage p, boolean first, long from) {
        long now = from, wait;
        while ((wait = p.next(true, first && now == from, now)) >= 0) now += wait;
        return now - from;
    }

    public static void main(String[] args) {
        EmptyPage p = new EmptyPage();
        check("a page with a tree", p.next(false, false, 1000), -1);
        check("an empty one", p.next(true, false, 1000), EmptyPage.AGAIN_MS);
        check("one that got its tree", p.next(false, false, 1300), -1);
        check("a view that stays empty", looks(p, false, 2000), EmptyPage.WAIT_MS);
        check("is left alone", p.next(true, false, 2000 + EmptyPage.WAIT_MS + EmptyPage.QUIET_MS - 1), -1);
        check("and looked at later", p.next(true, false, 2000 + EmptyPage.WAIT_MS + EmptyPage.QUIET_MS), EmptyPage.AGAIN_MS);
        p.next(false, false, 20000);
        check("the first page", looks(p, true, 20000) / 1000, EmptyPage.FIRST_MS / 1000);
        check("a page after a quiet one", p.next(false, false, 26000), -1);
        check("an empty one after it", p.next(true, false, 26001), EmptyPage.AGAIN_MS);
        if (failures > 0) System.exit(1);
        System.out.println("EmptyPageTest ok");
    }
}
