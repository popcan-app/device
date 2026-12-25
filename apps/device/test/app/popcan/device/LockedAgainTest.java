package app.popcan.device;

public final class LockedAgainTest {
    private static int failures;

    private static void check(String what, boolean got, boolean want) {
        if (got != want) {
            failures++;
            System.err.println(what + ": got " + got + ", want " + want);
        }
    }

    public static void main(String[] args) {
        LockedAgain l = new LockedAgain();
        check("not running yet", l.unlockNow(0, false), false);
        check("Android is still unlocking", l.unlockNow(100, true), false);
        check("just before the wait ends", l.unlockNow(100 + LockedAgain.WAIT_MS - 1, true), false);
        check("locked for the whole wait", l.unlockNow(100 + LockedAgain.WAIT_MS, true), true);
        check("not twice at once", l.unlockNow(150 + LockedAgain.WAIT_MS, true), false);
        check("again when it was in vain", l.unlockNow(100 + 2 * LockedAgain.WAIT_MS, true), true);
        check("has its key", l.unlockNow(2000, false), false);
        check("a new wait after the key went", l.unlockNow(5000, true), false);
        check("the new wait ends", l.unlockNow(5000 + LockedAgain.WAIT_MS, true), true);
        if (failures > 0) System.exit(1);
        System.out.println("LockedAgainTest ok");
    }
}
