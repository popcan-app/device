package app.popcan.device;

import java.util.concurrent.CancellationException;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;

public final class LaneTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (got == null ? want != null : !got.equals(want)) {
            failures++;
            System.err.println(what + ": got " + got + ", want " + want);
        }
    }

    private static String outcome(FirstTouch f, long ms) {
        try {
            return f.await(ms) ? "landed" : "pending";
        } catch (Exception e) {
            return e.getClass().getSimpleName() + " " + e.getMessage();
        }
    }

    public static void main(String[] args) throws Exception {
        Lane lane = new Lane();
        check("busy before anything ran", lane.busy(), false);
        CountDownLatch started = new CountDownLatch(1), hold = new CountDownLatch(1);
        Future<Void> running = lane.submit(null, () -> {
            started.countDown();
            hold.await();
            return null;
        });
        started.await();
        check("busy while a gesture runs", lane.busy(), true);

        FirstTouch refused = new FirstTouch();
        lane.submit(refused, () -> {
            throw new IllegalStateException("refused");
        });
        check("a touch behind another gesture", outcome(refused, 1), "pending");
        hold.countDown();
        check("a touch refused later", outcome(refused, 10_000), "IllegalStateException refused");
        running.get(10, TimeUnit.SECONDS);

        CountDownLatch again = new CountDownLatch(1), never = new CountDownLatch(1);
        Future<Void> broken = lane.submit(null, () -> {
            again.countDown();
            never.await();
            return null;
        });
        again.await();
        FirstTouch dropped = new FirstTouch();
        Future<Void> waited = lane.submit(dropped, () -> null);
        lane.close();
        check("a touch dropped with its display", outcome(dropped, 10_000), "Gone the display is gone");
        try {
            waited.get(10, TimeUnit.SECONDS);
            check("a dropped gesture", "done", "cancelled");
        } catch (CancellationException expected) {
        }
        try {
            broken.get(10, TimeUnit.SECONDS);
            check("the running gesture", "done", "interrupted");
        } catch (java.util.concurrent.ExecutionException e) {
            check("the running gesture", e.getCause().getClass().getSimpleName(), "InterruptedException");
        }
        check("busy after everything ended", lane.busy(), false);
        try {
            lane.submit(null, () -> null);
            check("a gesture on a closed lane", "taken", "Gone");
        } catch (Lane.Gone expected) {
        }

        if (failures > 0) System.exit(1);
        System.out.println("LaneTest ok");
        System.exit(0);
    }
}
