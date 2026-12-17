package app.popcan.device;

import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.List;
import java.util.Set;

final class StoreJobs {
    static final int WAITING = 8;
    static final int KEPT = 16;

    enum Cancel { UNKNOWN, WAITED, STOPPING, LATE }

    static final class Job {
        final String id;
        final String pkg;
        final long versionCode;
        final List<Integer> users;
        final Set<String> expected;
        final boolean grant;
        String stage = "queued";
        long bytes = -1;
        long total = -1;
        String code;
        private String stop;
        private boolean closed;

        Job(String id, String pkg, long versionCode, List<Integer> users, Set<String> expected, boolean grant) {
            this.id = id;
            this.pkg = pkg;
            this.versionCode = versionCode;
            this.users = users;
            this.expected = expected;
            this.grant = grant;
        }
    }

    static final class Full extends Exception {
        Full(String message) {
            super(message);
        }
    }

    private final ArrayDeque<Job> waiting = new ArrayDeque<>();
    private final ArrayDeque<Job> ended = new ArrayDeque<>();
    private Job running;

    synchronized int add(Job j) throws Full {
        if (waiting.size() >= WAITING) throw new Full("at most " + WAITING + " installs wait");
        for (Job other : live()) {
            if (other.id.equals(j.id)) throw new Full("an install with this id is under way");
            if (other.pkg.equals(j.pkg)) throw new Full(j.pkg + " is being installed");
        }
        ended.removeIf(old -> old.id.equals(j.id));
        waiting.add(j);
        notifyAll();
        return waiting.size() - 1 + (running == null ? 0 : 1);
    }

    synchronized Job take() throws InterruptedException {
        while (waiting.isEmpty()) wait();
        running = waiting.remove();
        return running;
    }

    synchronized Cancel cancel(String id, String code) {
        for (Job j : waiting) {
            if (!j.id.equals(id)) continue;
            waiting.remove(j);
            end(j, code);
            return Cancel.WAITED;
        }
        if (running == null || !running.id.equals(id)) return Cancel.UNKNOWN;
        if (running.closed) return Cancel.LATE;
        if (running.stop == null) running.stop = code;
        return Cancel.STOPPING;
    }

    synchronized List<Job> cancelAll(String code) {
        List<Job> out = new ArrayList<>(waiting);
        waiting.clear();
        for (Job j : out) end(j, code);
        if (running != null && !running.closed && running.stop == null) running.stop = code;
        return out;
    }

    synchronized String stopped(Job j) {
        return j.stop;
    }

    synchronized boolean close(Job j) {
        if (j.stop != null) return false;
        j.closed = true;
        return true;
    }

    synchronized void progress(Job j, String stage, long bytes, long total) {
        j.stage = stage;
        j.bytes = bytes;
        j.total = total;
    }

    synchronized void finish(Job j, String code) {
        if (running == j) running = null;
        end(j, code);
    }

    private void end(Job j, String code) {
        j.stage = code == null ? "installed" : "failed";
        j.code = code;
        j.bytes = j.total = -1;
        ended.add(j);
        while (ended.size() > KEPT) ended.remove();
    }

    private List<Job> live() {
        List<Job> out = new ArrayList<>();
        if (running != null) out.add(running);
        out.addAll(waiting);
        return out;
    }

    synchronized <T> List<T> list(java.util.function.Function<Job, T> f) {
        List<T> out = new ArrayList<>();
        for (Job j : ended) out.add(f.apply(j));
        for (Job j : live()) out.add(f.apply(j));
        return out;
    }
}
