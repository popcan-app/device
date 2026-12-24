package app.popcan.device;

import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

final class FirstTouch {
    static final long WAIT_MS = 1000;
    private final CompletableFuture<Void> taken = new CompletableFuture<>();

    void landed() {
        taken.complete(null);
    }

    void failed(Exception e) {
        taken.completeExceptionally(e);
    }

    void await(long ms) throws Exception {
        try {
            taken.get(ms, TimeUnit.MILLISECONDS);
        } catch (TimeoutException ignored) {
        } catch (ExecutionException e) {
            throw (Exception) e.getCause();
        }
    }
}
