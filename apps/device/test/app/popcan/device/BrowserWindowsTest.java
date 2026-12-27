package app.popcan.device;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Objects;
import java.util.Set;

public final class BrowserWindowsTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (!Objects.equals(got, want)) {
            failures++;
            System.err.println(what + ": got " + got + ", want " + want);
        }
    }

    private static Set<Integer> ids(Integer... ids) {
        return new HashSet<>(Arrays.asList(ids));
    }

    private static BrowserWindows.Window idle(int id, long used) {
        return new BrowserWindows.Window(id, 0, true, false, true, used);
    }

    private static BrowserWindows.Window owners(int id) {
        return new BrowserWindows.Window(id, 0, true, false, false, 0);
    }

    private static void limit() {
        check("6.5 GB", BrowserWindows.limit(6500L * 1024), 20);
        check("less", BrowserWindows.limit(6500L * 1024 - 1), 5);
        check("not known", BrowserWindows.limit(0), 20);
        check("free for the owner", BrowserWindows.spare(20), 2);
        check("free for the owner with less memory", BrowserWindows.spare(5), 1);
    }

    private static void room() {
        List<BrowserWindows.Window> all = new ArrayList<>(Arrays.asList(owners(1), idle(2, 30), idle(3, 10), idle(4, 20)));
        check("room is left", BrowserWindows.room(all, ids(), 5), Collections.emptyList());
        all.add(new BrowserWindows.Window(5, 0, true, true, true, 0));
        check("the oldest one nobody uses", BrowserWindows.room(all, ids(), 5), Collections.singletonList(3));
        check("not the window of a display", BrowserWindows.room(all, ids(3), 5), Collections.singletonList(4));
        check("as many as it takes", BrowserWindows.room(all, ids(), 4), Arrays.asList(3, 4));
        check("too few", BrowserWindows.room(all, ids(2, 3, 4), 5), null);
        check("the owner's stay", BrowserWindows.room(Arrays.asList(owners(1), owners(2)), ids(), 2), null);
        check("nothing to close", BrowserWindows.idle(all, ids(), -3), Collections.emptyList());
        check("no more than there are", BrowserWindows.idle(all, ids(), 9), Arrays.asList(3, 4, 2));
        List<BrowserWindows.Window> many = new ArrayList<>();
        int closed = 0;
        for (int id = 1; id <= 60; id++) {
            List<Integer> close = BrowserWindows.room(many, ids(id - 1), 20);
            closed += close.size();
            many.removeIf(w -> close.contains(w.id));
            many.add(idle(id, id));
        }
        check("windows after 60 opened", many.size(), 20);
        check("windows closed", closed, 40);
    }

    private static void newest() {
        List<BrowserWindows.Window> all = Arrays.asList(idle(7, 1), owners(9), new BrowserWindows.Window(11, 0, false, false, true, 5),
                new BrowserWindows.Window(12, 3, true, true, true, 5));
        check("newest", BrowserWindows.newest(all, 0, false), 9);
        check("newest that may be closed", BrowserWindows.newest(all, 0, true), 7);
        check("none", BrowserWindows.newest(all, 2, false), null);
    }

    private static void kept() {
        List<BrowserWindows.Window> all = Arrays.asList(idle(1, 1), idle(2, 2), idle(3, 3), idle(4, 4));
        check("the shared window behind another session stays", BrowserWindows.room(all, BrowserWindows.kept(Arrays.asList(all.get(0)), ids(4)), 4), Collections.singletonList(2));
        BrowserWindows.Window elsewhere = new BrowserWindows.Window(1, 3, true, false, true, 1);
        check("a shared window of another display does not", BrowserWindows.room(all, BrowserWindows.kept(Arrays.asList(elsewhere), ids(4)), 4), Collections.singletonList(1));
    }

    private static void arrival() {
        BrowserWindows.Arrival a = new BrowserWindows.Arrival(ids(1));
        check("nothing yet", a.stays(ids(1), true, 0), null);
        check("not refused before it came", a.refused(), false);
        check("just seen", a.stays(ids(1, 2), true, 100), null);
        check("ended at once", a.stays(ids(1), true, 200), null);
        check("refused", a.refused(), true);
        check("nothing is there", a.newest(), null);
        check("does not come back", a.stays(ids(1), true, 5000), null);

        BrowserWindows.Arrival b = new BrowserWindows.Arrival(ids());
        check("seen", b.stays(ids(4), true, 0), null);
        check("a little later", b.stays(ids(4), true, BrowserWindows.STAYS_MS - 1), null);
        check("stays", b.stays(ids(4), true, BrowserWindows.STAYS_MS), 4);

        BrowserWindows.Arrival c = new BrowserWindows.Arrival(ids());
        check("the process is not there", c.stays(ids(4), false, 0), null);
        check("still not", c.stays(ids(4), false, 3000), null);
        check("but it is there", c.newest(), 4);
        check("has just started", c.stays(ids(4), true, 3100), null);
        check("stays after the start", c.stays(ids(4), true, 3000 + BrowserWindows.STAYS_MS), 4);
    }

    public static void main(String[] args) {
        limit();
        room();
        newest();
        kept();
        arrival();
        if (failures > 0) System.exit(1);
        System.out.println("BrowserWindowsTest ok");
    }
}
