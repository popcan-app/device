package app.popcan.device;

import java.util.List;

public final class StoreJobsTest {
    public static void main(String[] args) throws Exception {
        StoreJobs q = new StoreJobs();
        StoreJobs.Job first = job(0);
        check(q.add(first) == 0 && q.take() == first, "the first runs at once");
        for (int i = 1; i <= StoreJobs.WAITING; i++) check(q.add(job(i)) == i, "job " + i + " waits behind " + i);
        full(q, job(99), "a full queue");
        check(q.cancel("3", "cancelled") == StoreJobs.Cancel.WAITED && q.cancel("3", "cancelled") == StoreJobs.Cancel.UNKNOWN, "a waiting job goes at once");
        full(q, new StoreJobs.Job("4", "com.example.new", 1, List.of(0), null, true), "an id in use");
        full(q, new StoreJobs.Job("new", "com.example.app0", 1, List.of(0), null, true), "an app being installed");
        check(q.add(job(3)) == StoreJobs.WAITING, "an ended id may come again");

        check(q.stopped(first) == null && q.cancel("0", "cancelled") == StoreJobs.Cancel.STOPPING && "cancelled".equals(q.stopped(first)), "a running job is told");
        check(q.cancel("0", "rejected") == StoreJobs.Cancel.STOPPING && "cancelled".equals(q.stopped(first)) && !q.close(first), "the first reason stays, and Android never gets it");
        q.finish(first, "cancelled");
        StoreJobs.Job second = q.take();
        check(second.id.equals("1") && q.close(second) && q.cancel("1", "cancelled") == StoreJobs.Cancel.LATE && q.stopped(second) == null, "too late once Android has it");
        List<StoreJobs.Job> dropped = q.cancelAll("rejected");
        check(dropped.size() == StoreJobs.WAITING - 1 && q.stopped(second) == null, "everything that waits goes, what Android has stays");
        q.finish(second, null);
        check(second.stage.equals("installed") && second.code == null && first.stage.equals("failed"), "how they ended");

        for (int i = 0; i < 3 * StoreJobs.KEPT; i++) {
            q.add(job(100 + i));
            q.finish(q.take(), null);
        }
        check(q.list(j -> j.id).size() == StoreJobs.KEPT, "old ends are forgotten");
    }

    private static StoreJobs.Job job(int i) {
        return new StoreJobs.Job(String.valueOf(i), "com.example.app" + i, 1, List.of(0), null, true);
    }

    private static void full(StoreJobs q, StoreJobs.Job j, String what) {
        try {
            q.add(j);
        } catch (StoreJobs.Full e) {
            return;
        }
        throw new AssertionError(what);
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
