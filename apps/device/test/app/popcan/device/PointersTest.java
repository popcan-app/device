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
        int owner = 10075, removals;
        final List<String> log = new ArrayList<>();

        @Override
        public boolean send(long downTime, long now, int action, Pointers.P[] ps, boolean wait, int uid) {
            int a = action & 0xff;
            if (uid >= 0 && uid != owner && (a == Pointers.DOWN || a == Pointers.POINTER_DOWN)) {
                log.add(name(a) + "?");
                throw new Pointers.Mismatch();
            }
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
            if (a == Pointers.UP && removals > 0) {
                removals--;
                down.clear();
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
        Pointers.Cover gone = () -> Pointers.Cover.GONE;
        for (int k : new int[] {Pointers.Cover.COVERED, Pointers.Cover.UNKNOWN}) {
            for (int uid : new int[] {-1, 10075}) {
                c = new FakeClock();
                d = new Dispatcher();
                d.window = true;
                d.clock = c;
                d.coveredUntil = Long.MAX_VALUE;
                s = new Pointers.Stroke(d, uid, c.t, false);
                check("cover " + k + " of uid " + uid + " is not waited for", s.press(c, Pointers.DOWN, one, true, () -> k),
                        k == Pointers.Cover.COVERED ? Pointers.COVERED : Pointers.REFUSED);
                check("cover " + k + " of uid " + uid + " gets one attempt", String.join(" ", d.log), "DOWN CANCEL! DOWN CANCEL!");
                check("cover " + k + " of uid " + uid + " takes no time", c.t, 1000L);
            }
        }

        int[] asked = new int[1];
        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = Long.MAX_VALUE;
        d.failCost = Pointers.SLOW_MS;
        s = new Pointers.Stroke(d, 10075, c.t, false);
        check("a slow failure is not retried", s.press(c, Pointers.DOWN, one, true, () -> {
            asked[0]++;
            return Pointers.Cover.GONE;
        }), Pointers.REFUSED);
        check("one attempt", String.join(" ", d.log), "DOWN CANCEL! DOWN CANCEL!");
        check("no cover asked after a slow failure", asked[0], 0);

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = Long.MAX_VALUE;
        Dispatcher slowNext = d;
        s = new Pointers.Stroke(d, 10075, c.t, false);
        check("a slow failure after a fast one is a plain refusal", s.press(c, Pointers.DOWN, one, true, () -> {
            slowNext.failCost = Pointers.SLOW_MS;
            return Pointers.Cover.GONE;
        }), Pointers.REFUSED);

        c = new FakeClock();
        d = new Dispatcher();
        d.window = false;
        s = new Pointers.Stroke(d, 10075, c.t, false);
        check("only a first touch waits", s.press(c, Pointers.UP, one, true, gone), Pointers.REFUSED);
        check("no wait for it", c.t, 1000L);

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = c.t + 200;
        s = new Pointers.Stroke(d, 10075, c.t, false);
        check("a first touch for the top app waits for a window that is going away", s.press(c, Pointers.DOWN, one, true, gone), Pointers.LANDED);
        check("it landed once the window went", c.t >= d.coveredUntil, true);

        c = new FakeClock();
        long start = c.t;
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = Long.MAX_VALUE;
        s = new Pointers.Stroke(d, 10075, c.t, true);
        check("a removed window that stays", s.press(c, Pointers.DOWN, one, true, gone), Pointers.REFUSED);
        check("is given up within the settle time too", c.t - start <= Pointers.SETTLE_MS, true);

        for (boolean targeted : new boolean[] {true, false}) {
            c = new FakeClock();
            d = new Dispatcher();
            d.window = true;
            d.clock = c;
            d.coveredUntil = Long.MAX_VALUE;
            s = new Pointers.Stroke(d, targeted ? 10075 : -1, c.t, true);
            Pointers.Cover k = targeted ? () -> Pointers.Cover.UNKNOWN : gone;
            check("an unknown cover of a targeted press, or a removed window of an untargeted one " + targeted, s.press(c, Pointers.DOWN, one, true, k),
                    Pointers.REFUSED);
            check("is not retried " + targeted, String.join(" ", d.log), "DOWN CANCEL! DOWN CANCEL!");
            check("and takes no time " + targeted, c.t, 1000L);
        }

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.owner = 1000;
        s = new Pointers.Stroke(d, 10075, c.t, true);
        check("a first touch on another uid's window", s.press(c, Pointers.DOWN, one, true, gone), Pointers.LANDED);
        check("goes there untargeted", String.join(" ", d.log), "DOWN? DOWN");
        d.removals = 1;
        check("and is never restarted", s.follow(c, Pointers.UP, one, true), false);

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = Long.MAX_VALUE;
        Dispatcher moved = d;
        s = new Pointers.Stroke(d, 10075, c.t, true);
        check("another uid's window after a retry is refused", s.press(c, Pointers.DOWN, one, true, () -> {
            moved.coveredUntil = 0;
            moved.owner = 1000;
            return Pointers.Cover.GONE;
        }), Pointers.REFUSED);

        for (int shows : new int[] {0, 2, Integer.MAX_VALUE}) {
            c = new FakeClock();
            long pressed = c.t;
            d = new Dispatcher();
            d.window = false;
            d.clock = c;
            d.owner = 1000;
            Dispatcher app = d;
            int[] checks = new int[1];
            s = new Pointers.Stroke(d, 10075, c.t, true);
            int r = s.press(c, Pointers.DOWN, one, true, () -> {
                if (checks[0]++ == shows) {
                    app.window = true;
                    app.owner = 10075;
                }
                return Pointers.Cover.STARTING;
            });
            check("a press before the app's window is up " + shows, r, shows == Integer.MAX_VALUE ? Pointers.REFUSED : Pointers.LANDED);
            check("stays within the settle time " + shows, c.t - pressed <= Pointers.STARTING_MS, true);
            int sent = 0;
            for (String l : d.log) if (l.startsWith("DOWN") && !l.equals("DOWN?")) sent++;
            check("goes untargeted only once " + shows, sent, r == Pointers.LANDED ? 4 : 2);
        }

        for (long draws : new long[] {Pointers.SETTLE_MS + 500, Pointers.STARTING_MS + 500}) {
            c = new FakeClock();
            d = new Dispatcher();
            d.window = false;
            d.clock = c;
            d.owner = 1000;
            FakeClock drawing = c;
            Dispatcher slow = d;
            long up = c.t + draws;
            boolean comes = draws < Pointers.STARTING_MS;
            int[] settles = new int[1];
            s = new Pointers.Stroke(d, 10075, c.t, true);
            int r = s.press(c, Pointers.DOWN, one, true, new Pointers.Cover() {
                @Override
                public int check() {
                    if (drawing.t >= up) {
                        slow.window = true;
                        slow.owner = 10075;
                    }
                    return STARTING;
                }

                @Override
                public void settle() {
                    settles[0]++;
                    drawing.t += 4000;
                }
            });
            check("a slow first picture is waited for " + draws, r, comes ? Pointers.LANDED : Pointers.REFUSED);
            check("then the end of the animation, once " + draws, settles[0], comes ? 1 : 0);
            if (!comes) continue;
            check("the touch that found the window is taken back before the real one", String.join(" ", d.log).endsWith("DOWN CANCEL DOWN"), true);
            check("and the page gets time to answer", c.t >= up + 4000 + Pointers.READY_MS, true);
        }

        c = new FakeClock();
        d = new Dispatcher();
        d.window = false;
        d.clock = c;
        d.owner = 1000;
        Dispatcher dialog = d;
        int[] looks = new int[1];
        s = new Pointers.Stroke(d, 10075, c.t, true);
        check("a window of another uid that comes up instead is refused", s.press(c, Pointers.DOWN, one, true, () -> {
            dialog.window = true;
            return looks[0]++ == 0 ? Pointers.Cover.STARTING : Pointers.Cover.UNKNOWN;
        }), Pointers.REFUSED);
        check("and never touched", String.join(" ", d.log).endsWith("DOWN?"), true);

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = Long.MAX_VALUE;
        Dispatcher left = d;
        int[] steps = new int[1];
        s = new Pointers.Stroke(d, 10075, c.t, false);
        check("a removed window that leaves only the sink is waited for", s.press(c, Pointers.DOWN, one, true, () -> {
            left.coveredUntil = 0;
            left.owner = steps[0]++ == 0 ? 1000 : 10075;
            return steps[0] == 1 ? Pointers.Cover.GONE : Pointers.Cover.STARTING;
        }), Pointers.LANDED);

        c = new FakeClock();
        d = new Dispatcher();
        d.clock = c;
        d.owner = 1000;
        d.removals = 1;
        FakeClock fresh = c;
        Dispatcher menuApp = d;
        int[] presses = new int[1];
        boolean[] ended = new boolean[1];
        Pointers.gesture(d, c, 10075, false, st -> {
            presses[0]++;
            st.press(fresh, Pointers.DOWN, one, true, () -> {
                menuApp.window = true;
                menuApp.owner = 10075;
                return Pointers.Cover.STARTING;
            });
            fresh.t += 50;
            ended[0] = st.follow(fresh, Pointers.UP, one, true);
        });
        check("a window that came up and goes away on the down gets no second tap", presses[0], 1);
        check("and its up is refused", ended[0], false);

        for (int removals : new int[] {1, 2}) {
            c = new FakeClock();
            d = new Dispatcher();
            d.window = true;
            d.clock = c;
            d.removals = removals;
            FakeClock clock = c;
            Dispatcher app = d;
            int[] runs = new int[1];
            Pointers.gesture(d, c, 10075, true, st -> {
                runs[0]++;
                check("restarted press " + removals, st.press(clock, Pointers.DOWN, one, true, gone), Pointers.LANDED);
                clock.t += 50;
                check("restarted up " + removals, st.follow(clock, Pointers.UP, one, true), true);
            });
            check("a tap whose window went away is sent again " + removals, runs[0], removals + 1);
            check("nothing held after the restarted tap " + removals, ids(app), "");
        }

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.removals = 1;
        FakeClock closing = c;
        Dispatcher under = d;
        int[] tries = new int[1];
        Pointers.gesture(d, c, 10075, true, st -> {
            tries[0]++;
            check("a restart waits its own second for a removed window", st.press(closing, Pointers.DOWN, one, true, gone), Pointers.LANDED);
            if (tries[0] == 1) {
                closing.t += Pointers.SETTLE_MS - 100;
                under.coveredUntil = closing.t + 600;
            }
            st.follow(closing, Pointers.UP, one, true);
        });
        check("the late restart landed", tries[0], 2);

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.removals = 1;
        FakeClock popup = c;
        Dispatcher menu = d;
        int[] taps = new int[1];
        boolean[] up = new boolean[1];
        Pointers.gesture(d, c, 10075, false, st -> {
            taps[0]++;
            st.press(popup, Pointers.DOWN, one, true, gone);
            popup.t += 50;
            up[0] = st.follow(popup, Pointers.UP, one, true);
        });
        check("a window that goes away on the down itself gets no second tap", taps[0], 1);
        check("its up is refused", up[0], false);
        check("one down only", String.join(" ", menu.log), "DOWN UP CANCEL!");

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.coveredUntil = c.t + 100;
        d.removals = 1;
        FakeClock waited = c;
        int[] again = new int[1];
        Pointers.gesture(d, c, 10075, false, st -> {
            again[0]++;
            st.press(waited, Pointers.DOWN, one, true, gone);
            waited.t += 50;
            st.follow(waited, Pointers.UP, one, true);
        });
        check("a down that waited for a closing window is sent again without a back key", again[0], 2);

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.removals = 1;
        FakeClock late = c;
        try {
            Pointers.gesture(d, c, 10075, true, st -> {
                st.press(late, Pointers.DOWN, one, true, gone);
                late.t += Pointers.SETTLE_MS;
                if (!st.follow(late, Pointers.UP, one, true)) throw new IllegalStateException("refused");
            });
            check("a window lost after the settle time", "landed", "refused");
        } catch (IllegalStateException e) {
            check("a window lost after the settle time", e.getMessage(), "refused");
        }

        c = new FakeClock();
        d = new Dispatcher();
        d.window = true;
        d.clock = c;
        d.removals = 1;
        s = new Pointers.Stroke(d);
        s.send(c.t, Pointers.DOWN, one, true);
        check("an untargeted gesture that loses its window is refused", s.follow(c, Pointers.UP, one, true), false);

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
