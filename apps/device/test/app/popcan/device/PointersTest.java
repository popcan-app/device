package app.popcan.device;

import java.util.ArrayList;
import java.util.List;
import java.util.TreeSet;

public final class PointersTest {
    private static int failures;

    private static final class FakeClock implements Pointers.Clock {
        long t = 1000;

        @Override
        public long now() {
            return t;
        }

        @Override
        public void sleep(long ms) {
            t += ms;
        }
    }

    private static final class Dispatcher implements Pointers.Sink {
        final TreeSet<Integer> down = new TreeSet<>();
        boolean window;
        FakeClock clock;
        long coveredUntil, failCost;
        final List<String> log = new ArrayList<>();

        @Override
        public boolean send(long downTime, long now, int action, Pointers.P[] ps, boolean wait) {
            int a = action & 0xff;
            int index = action >> 8;
            boolean consistent;
            switch (a) {
                case Pointers.DOWN:
                    consistent = down.isEmpty();
                    if (consistent) down.add(ps[0].id);
                    break;
                case Pointers.POINTER_DOWN:
                    consistent = !down.isEmpty() && down.add(ps[index].id);
                    break;
                case Pointers.MOVE:
                    consistent = !down.isEmpty();
                    break;
                case Pointers.POINTER_UP:
                    consistent = down.remove(ps[index].id);
                    break;
                default:
                    consistent = !down.isEmpty();
                    down.clear();
            }
            log.add(name(a) + (consistent ? "" : "!"));
            if (!consistent) return false;
            if (a == Pointers.DOWN && clock != null && clock.t < coveredUntil) {
                down.clear();
                clock.t += failCost;
                return false;
            }
            return !wait || window;
        }
    }

    public static void main(String[] args) throws Exception {
        check("down", Pointers.action("down", 1, 0), Pointers.DOWN);
        check("pointer down", Pointers.action("down", 2, 1), Pointers.POINTER_DOWN | (1 << 8));
        check("pointer up", Pointers.action("up", 3, 2), Pointers.POINTER_UP | (2 << 8));
        check("up", Pointers.action("up", 1, 0), Pointers.UP);
        check("cancel", Pointers.action("cancel", 2, 1), Pointers.CANCEL);
        try {
            Pointers.action("hover", 1, 0);
            failures++;
            System.err.println("hover: no error");
        } catch (IllegalArgumentException expected) {
        }

        Pointers.P[] two = {new Pointers.P(0, 1, 1), new Pointers.P(1, 2, 2)};
        check("after pointer up", ids(Pointers.after(Pointers.POINTER_UP | (1 << 8), two)), "0");
        check("after up", ids(Pointers.after(Pointers.UP, two)), "");
        check("after move", ids(Pointers.after(Pointers.MOVE, two)), "0 1");

        Dispatcher d = new Dispatcher();
        check("tap on an empty display", tap(d), false);
        check("nothing held after it", ids(d), "");
        d.window = true;
        check("tap once the app shows", tap(d), true);
        check("tap again", tap(d), true);
        check("nothing held", ids(d), "");

        d = new Dispatcher();
        d.window = true;
        d.down.add(0);
        check("tap after a lost gesture", tap(d), true);
        check("it cancelled first", String.join(" ", d.log), "DOWN! CANCEL DOWN MOVE UP");

        d = new Dispatcher();
        d.window = true;
        Pointers.Stroke s = new Pointers.Stroke(d);
        Pointers.P[] one = {new Pointers.P(0, 1, 1)};
        s.send(1, Pointers.DOWN, one, true);
        s.send(2, Pointers.POINTER_DOWN | (1 << 8), two, true);
        s.abandon(3);
        check("abandoned gesture held", ids(d), "");
        check("tap after an abandoned gesture", tap(d), true);

        d = new Dispatcher();
        d.window = true;
        s = new Pointers.Stroke(d);
        s.send(1, Pointers.DOWN, one, true);
        d.window = false;
        check("up refused", s.send(2, Pointers.UP, one, true), false);
        d.window = true;
        check("tap after a refused up", tap(d), true);

        FakeClock c = new FakeClock();
        int[] asked = new int[1];
        Pointers.Cover system = () -> {
            asked[0]++;
            return Pointers.Cover.SYSTEM;
        };
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = c.t + 300;
        s = new Pointers.Stroke(d);
        check("first touch waits for a fading system cover", s.press(c, Pointers.DOWN, one, true, system), Pointers.LANDED);
        check("it landed once the cover went", c.t >= d.coveredUntil && c.t < d.coveredUntil + Pointers.SETTLE_STEP_MS, true);
        check("then the gesture goes on", s.send(c.t, Pointers.UP, one, true), true);
        check("nothing held after the settled tap", ids(d), "");

        c = new FakeClock();
        long start = c.t;
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = Long.MAX_VALUE;
        s = new Pointers.Stroke(d);
        check("a system cover that stays", s.press(c, Pointers.DOWN, one, true, system), Pointers.COVERED);
        check("is given up within the settle time", c.t - start <= Pointers.SETTLE_MS && c.t - start >= Pointers.SETTLE_MS - Pointers.SETTLE_STEP_MS, true);
        check("nothing held after giving up", ids(d), "");

        for (int k : new int[] {Pointers.Cover.APP, Pointers.Cover.UNKNOWN}) {
            c = new FakeClock();
            d = new Dispatcher();
            d.window = true;
            d.clock = c;
            d.coveredUntil = Long.MAX_VALUE;
            s = new Pointers.Stroke(d);
            check("cover " + k + " is not waited for", s.press(c, Pointers.DOWN, one, true, () -> k),
                    k == Pointers.Cover.APP ? Pointers.COVERED : Pointers.REFUSED);
            check("cover " + k + " gets one attempt", String.join(" ", d.log), "DOWN CANCEL! DOWN CANCEL!");
            check("cover " + k + " takes no time", c.t, 1000L);
        }

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = Long.MAX_VALUE;
        d.failCost = Pointers.SLOW_MS;
        asked[0] = 0;
        s = new Pointers.Stroke(d);
        check("a slow failure is not retried", s.press(c, Pointers.DOWN, one, true, system), Pointers.REFUSED);
        check("one attempt", String.join(" ", d.log), "DOWN CANCEL! DOWN CANCEL!");
        check("no cover asked after a slow failure", asked[0], 0);

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = Long.MAX_VALUE;
        Dispatcher slowNext = d;
        s = new Pointers.Stroke(d);
        check("a slow failure after a fast one is a plain refusal", s.press(c, Pointers.DOWN, one, true, () -> {
            slowNext.failCost = Pointers.SLOW_MS;
            return Pointers.Cover.SYSTEM;
        }), Pointers.REFUSED);

        c = new FakeClock();
        d = new Dispatcher();
        d.window = false;
        s = new Pointers.Stroke(d);
        check("only a first touch waits", s.press(c, Pointers.UP, one, true, system), Pointers.REFUSED);
        check("no wait for it", c.t, 1000L);

        if (failures > 0) {
            System.err.println(failures + " failures");
            System.exit(1);
        }
        System.out.println("PointersTest ok");
    }

    private static boolean tap(Dispatcher d) throws Exception {
        Pointers.Stroke s = new Pointers.Stroke(d);
        Pointers.P[] p = {new Pointers.P(0, 300, 600)};
        if (!s.send(1, Pointers.DOWN, p, true)) return false;
        s.send(2, Pointers.MOVE, p, false);
        return s.send(3, Pointers.UP, p, true);
    }

    private static String name(int a) {
        switch (a) {
            case Pointers.DOWN:
                return "DOWN";
            case Pointers.UP:
                return "UP";
            case Pointers.MOVE:
                return "MOVE";
            case Pointers.CANCEL:
                return "CANCEL";
            case Pointers.POINTER_DOWN:
                return "POINTER_DOWN";
            default:
                return "POINTER_UP";
        }
    }

    private static String ids(Dispatcher d) {
        List<String> out = new ArrayList<>();
        for (int id : d.down) out.add(String.valueOf(id));
        return String.join(" ", out);
    }

    private static String ids(Pointers.P[] ps) {
        List<String> out = new ArrayList<>();
        for (Pointers.P p : ps) out.add(String.valueOf(p.id));
        return String.join(" ", out);
    }

    private static void check(String name, Object got, Object want) {
        if (!want.equals(got)) {
            failures++;
            System.err.println(name + ": got [" + got + "], want [" + want + "]");
        }
    }
}
