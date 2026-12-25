package app.popcan.device;

public final class AutofillPendingTest {
    public static void main(String[] args) throws Exception {
        AutofillPending p = new AutofillPending();

        check(!p.deliver("missing", "v"), "deliver to an unknown id fails");
        check(!p.cancel("missing"), "cancel of an unknown id fails");
        check(!p.register(null) && !p.register(""), "a null or empty id cannot be registered");

        check(p.register("a"), "a fresh id registers");
        check(!p.register("a"), "a duplicate id does not register");
        check(!p.deliver("a", null), "a null value is never delivered");
        check(!p.deliver(null, "v"), "a null id is never delivered");
        check(p.deliver("a", "v1"), "the matching live id takes the value");
        check(!p.deliver("a", "v2"), "an already-completed id rejects a second delivery");
        check("v1".equals(p.await("a", 1000)), "the awaiter receives exactly the delivered value");

        check(p.register("b"), "a second id registers");
        check(p.cancel("b"), "cancel removes the slot");
        check(!p.cancel("b"), "cancel of an already-removed slot fails");
        check(!p.deliver("b", "v"), "deliver to a cancelled id fails");

        check(p.register("c") && p.register("d"), "two live ids register");
        check(p.deliver("c", "vc"), "only the matching id is delivered");
        check(!p.deliver("c", "late"), "the completed id rejects a replay");
        check("vc".equals(p.await("c", 1000)), "the matching id's value arrives");
        check(p.await("d", 50) == null, "a never-delivered id times out to null");

        check(p.register("e") && p.open("e") && !p.open("missing"), "a live id is open");
        long[] waited = {-1};
        Thread w = new Thread(() -> {
            long start = System.nanoTime();
            try {
                if (p.await("e", 20_000) == null) waited[0] = (System.nanoTime() - start) / 1_000_000;
            } catch (InterruptedException ignored) {
            }
        });
        w.start();
        while (w.getState() != Thread.State.TIMED_WAITING) Thread.onSpinWait();
        check(p.cancel("e") && !p.open("e"), "a cancelled id is closed");
        w.join(10_000);
        check(waited[0] >= 0 && waited[0] < 10_000, "a cancel wakes the one who waits, with nothing");

        AutofillPending q = new AutofillPending();
        for (int i = 0; i < AutofillPending.MAX; i++) check(q.register("id" + i), "ids up to the cap register");
        check(!q.register("overflow"), "registration is capped");
        check(q.cancel("id0") && q.register("overflow"), "a freed slot admits a new id");
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
