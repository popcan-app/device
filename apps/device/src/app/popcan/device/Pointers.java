package app.popcan.device;

final class Pointers {
    static final int DOWN = 0, UP = 1, MOVE = 2, CANCEL = 3, POINTER_DOWN = 5, POINTER_UP = 6;
    private static final int INDEX_SHIFT = 8, MASK = 0xff;
    static final P[] NONE = new P[0];
    static final long SETTLE_MS = 1000, SETTLE_STEP_MS = 50, SLOW_MS = 500, STARTING_MS = 3000, READY_MS = 500;
    static final int LANDED = 0, REFUSED = 1, COVERED = 2;

    static final class P {
        final int id;
        final float x, y;

        P(int id, float x, float y) {
            this.id = id;
            this.x = x;
            this.y = y;
        }
    }

    private Pointers() {}

    static int action(String type, int count, int index) {
        switch (type) {
            case "down":
                return count == 1 ? DOWN : POINTER_DOWN | (index << INDEX_SHIFT);
            case "move":
                return MOVE;
            case "up":
                return count == 1 ? UP : POINTER_UP | (index << INDEX_SHIFT);
            case "cancel":
                return CANCEL;
            default:
                throw new IllegalArgumentException("type is down, move, up or cancel");
        }
    }

    static boolean starts(int action) {
        return (action & MASK) == DOWN;
    }

    static P[] after(int action, P[] ps) {
        int a = action & MASK;
        if (a == UP || a == CANCEL) return NONE;
        if (a != POINTER_UP) return ps;
        int index = action >> INDEX_SHIFT;
        P[] out = new P[ps.length - 1];
        for (int i = 0, k = 0; i < ps.length; i++) if (i != index) out[k++] = ps[i];
        return out;
    }

    static P[] held(int action, P[] ps) {
        return (action & MASK) == CANCEL ? NONE : ps;
    }

    interface Sink {
        boolean send(long down, long now, int action, P[] ps, boolean wait, int uid) throws Exception;
    }

    static final class Mismatch extends RuntimeException {
        Mismatch() {
            super(null, null, false, false);
        }
    }

    static final class Lost extends Exception {
        Lost() {
            super(null, null, false, false);
        }
    }

    interface Body {
        void run(Stroke s) throws Exception;
    }

    interface Clock {
        long now();

        void sleep(long ms);
    }

    interface Cover {
        int UNKNOWN = 0, COVERED = 1, GONE = 2, STARTING = 3;

        int check();

        default void settle() {
        }
    }

    static final int MAX_RESTARTS = 5;

    static void gesture(Sink sink, Clock c, int uid, boolean closing, Body body) throws Exception {
        long start = c.now();
        for (int restarts = 0; ; restarts++) {
            Stroke s = new Stroke(sink, uid, start, closing);
            try {
                body.run(s);
                return;
            } catch (Lost l) {
                s.abandon(c.now());
                if (restarts >= MAX_RESTARTS) throw l;
            } catch (Exception e) {
                s.abandon(c.now());
                throw e;
            }
        }
    }

    static final class Stroke {
        private final Sink sink;
        private final long start;
        private final boolean closing;
        private int uid;
        private boolean owned;
        private long down;
        private P[] held = NONE;

        Stroke(Sink sink) {
            this(sink, -1, 0, false);
        }

        Stroke(Sink sink, int uid, long start, boolean closing) {
            this.sink = sink;
            this.uid = uid;
            this.start = start;
            this.closing = closing;
        }

        boolean send(long now, int action, P[] ps, boolean wait) throws Exception {
            if (starts(action) || down == 0) down = now;
            if (!sink.send(down, now, action, ps, wait, uid)) {
                held = NONE;
                cancel(now, held(action, ps));
                if (!starts(action)) return false;
                if (!sink.send(down, now, action, ps, wait, uid)) {
                    cancel(now, ps);
                    return false;
                }
            }
            held = after(action, ps);
            return true;
        }

        int press(Clock c, int action, P[] ps, boolean wait, Cover cover) throws Exception {
            boolean first = true, refused = false, waited = false, ready = false;
            int top = uid;
            long from = c.now();
            while (true) {
                long t = c.now();
                boolean ok;
                try {
                    ok = send(t, action, ps, wait);
                } catch (Mismatch m) {
                    if (!starts(action)) return REFUSED;
                    if (!first) {
                        if (cover.check() != Cover.STARTING || c.now() + SETTLE_STEP_MS - from > STARTING_MS) return REFUSED;
                        refused = false;
                        waited = true;
                        c.sleep(SETTLE_STEP_MS);
                        continue;
                    }
                    uid = -1;
                    first = false;
                    continue;
                }
                first = false;
                if (ok && waited && !ready) {
                    abandon(c.now());
                    cover.settle();
                    c.sleep(READY_MS);
                    from = c.now();
                    ready = true;
                    continue;
                }
                if (ok) {
                    owned = starts(action) && uid >= 0 && (closing || refused);
                    return LANDED;
                }
                if (!starts(action) || c.now() - t >= SLOW_MS) return REFUSED;
                int k = cover.check();
                if (k == Cover.COVERED) return COVERED;
                refused = k == Cover.GONE;
                if (k == Cover.STARTING) uid = top;
                if (k == Cover.UNKNOWN || uid < 0 || c.now() + SETTLE_STEP_MS - from > (k == Cover.STARTING ? STARTING_MS : SETTLE_MS)) return REFUSED;
                if (k == Cover.STARTING) waited = true;
                c.sleep(SETTLE_STEP_MS);
            }
        }

        boolean follow(Clock c, int action, P[] ps, boolean wait) throws Exception {
            long t = c.now();
            boolean ok;
            try {
                ok = send(t, action, ps, wait);
            } catch (Mismatch m) {
                ok = false;
            }
            if (ok) return true;
            if (owned && c.now() - t < SLOW_MS && c.now() - start < SETTLE_MS) throw new Lost();
            return false;
        }

        void abandon(long now) {
            cancel(now, held);
            held = NONE;
        }

        private void cancel(long now, P[] ps) {
            if (ps.length == 0) return;
            try {
                sink.send(down, now, CANCEL, ps, false, uid);
            } catch (Exception ignored) {
            }
        }
    }
}
