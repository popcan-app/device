package app.popcan.device;

import java.util.concurrent.Callable;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.FutureTask;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.atomic.AtomicInteger;

final class Lane {
    static final class Gone extends Exception {
        Gone() {
            super("the display is gone");
        }
    }

    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private final AtomicInteger open = new AtomicInteger();

    private final class Task extends FutureTask<Void> {
        private final FirstTouch first;

        Task(FirstTouch first, Callable<Void> job) {
            super(job);
            this.first = first;
        }

        @Override
        protected void done() {
            if (!isCancelled()) return;
            open.decrementAndGet();
            if (first != null) first.failed(new Gone());
        }
    }

    boolean busy() {
        return open.get() > 0;
    }

    Future<Void> submit(FirstTouch first, Callable<Void> job) throws Gone {
        Task t = new Task(first, () -> {
            try {
                return job.call();
            } catch (Exception e) {
                if (first != null) first.failed(e);
                throw e;
            } finally {
                open.decrementAndGet();
            }
        });
        open.incrementAndGet();
        try {
            worker.execute(t);
        } catch (RejectedExecutionException e) {
            t.cancel(false);
            throw new Gone();
        }
        return t;
    }

    void close() {
        for (Runnable r : worker.shutdownNow()) ((Future<?>) r).cancel(false);
    }
}
