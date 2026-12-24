package app.popcan.device;

public final class ScrollsTest {
    private static int failures;

    private static void check(String what, boolean got, boolean want) {
        if (got == want) return;
        failures++;
        System.out.println(what + ": " + got + ", want " + want);
    }

    public static void main(String[] args) {
        Scrolls s = new Scrolls();
        s.hear(0);
        check("nothing scrolled", s.moving(-1, 1000), false);
        check("nothing scrolled, just booted", s.still(0, 0), true);
        s.scrolled(1, 1000);
        check("a scroll 299 ms before the read", s.moving(1, 1299), true);
        check("a scroll 300 ms before the read", s.moving(1, 1300), false);
        check("still too early", s.still(1, 1299), false);
        check("still", s.still(1, 1300), true);
        check("another display", s.moving(0, 1000), false);
        check("every display", s.moving(-1, 1000), true);
        s.scrolled(1, 5000);
        check("a scroll during a long read", s.moving(1, 2000), true);
        s.scrolled(2, 8000);
        check("another display's scroll does not hide it", s.moving(1, 2000), true);

        s = new Scrolls();
        s.dragged(0, 10000);
        s.hear(10500);
        check("a fling nobody listened to", s.moving(0, 10600), true);
        check("on every display", s.moving(-1, 10600), true);
        check("not on another", s.moving(1, 10600), false);
        check("silence since", s.moving(0, 10800), false);
        s.hear(15000);
        check("a drag too long ago", s.moving(0, 15000), false);
        if (failures > 0) System.exit(1);
        System.out.println("ScrollsTest ok");
    }
}
