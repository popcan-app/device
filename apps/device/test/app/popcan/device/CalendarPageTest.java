package app.popcan.device;

public final class CalendarPageTest {
    public static void main(String[] args) {
        CalendarPage p = new CalendarPage(2);
        check("the first items fit", p.take(10) && p.take(10));
        check("no more than asked for", !p.take(1));

        p = new CalendarPage(500);
        check("a huge first item still goes out", p.take(CalendarPage.CHARS * 2));
        check("nothing beside a huge one", !p.take(1));

        p = new CalendarPage(500);
        int n = 0;
        while (p.take(6000)) n++;
        check("long events make a short page", n == CalendarPage.CHARS / 6000);

        check("nothing is null", CalendarPage.cut(null, 3) == null);
        check("short text stays", CalendarPage.cut("abc", 3).equals("abc"));
        check("long text is cut", CalendarPage.cut("abcd", 3).equals("abc"));
        check("a pair is never halved", CalendarPage.cut("ab\uD83D\uDE00", 3).equals("ab"));
        System.out.println("CalendarPageTest ok");
    }

    private static void check(String what, boolean ok) {
        if (!ok) throw new AssertionError(what);
    }
}
