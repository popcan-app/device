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

        s = new Scrolls();
        s.page(3, 0, 26000, 0, 90000, 20000);
        s.page(3, 0, 14859, 0, 90000, 20270);
        check("a page between two late frames", s.still(3, 20270 + 1100), false);
        check("a read between them", s.moving(3, 20270 + 1100), true);
        check("another display is not held up", s.still(0, 20600), true);
        check("a page that never went on", s.still(3, 20270 + Scrolls.STARVED_MS), true);
        s.page(3, 0, 14820, 0, 90000, 22000);
        check("the last small step", s.still(3, 22299), false);
        check("300 ms after the last small step", s.still(3, 22300), true);
        s.page(3, 0, 0, 0, 90000, 23000);
        check("stopped by the top", s.still(3, 23300), true);
        s.page(3, 0, 90000, 0, 90000, 24000);
        check("stopped by the bottom", s.still(3, 24300), true);
        s.page(3, 500, 90000, 2000, 90000, 25000);
        check("sideways", s.still(3, 25300), false);
        s.scrolled(3, 26500);
        check("something in the page after it stopped", s.still(3, 27800), true);
        if (failures > 0) System.exit(1);
        System.out.println("ScrollsTest ok");
    }
}
