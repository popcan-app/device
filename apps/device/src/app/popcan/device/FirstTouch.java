package app.popcan.device;

import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

final class FirstTouch {
    static final long WAIT_MS = 1000, BUSY_MS = 100;
    private final CompletableFuture<Void> taken = new CompletableFuture<>();

    static long patience(boolean busy, long delay) {
        long ms = busy ? BUSY_MS : WAIT_MS;
        return delay >= ms ? 0 : ms;
    }

    void landed() {
        taken.complete(null);
    }

    void failed(Exception e) {
        taken.completeExceptionally(e);
    }

    boolean await(long ms) throws Exception {
        try {
            taken.get(ms, TimeUnit.MILLISECONDS);
            return true;
        } catch (TimeoutException e) {
            return false;
        } catch (ExecutionException e) {
            throw (Exception) e.getCause();
        }
    }
}
