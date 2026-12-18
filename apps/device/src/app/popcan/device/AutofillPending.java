package app.popcan.device;

import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.BlockingQueue;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.TimeUnit;

final class AutofillPending {
    static final int MAX = 64;

    private static final class Slot {
        final BlockingQueue<Object> queue = new ArrayBlockingQueue<>(1);
        volatile boolean done;
    }

    private final ConcurrentHashMap<String, Slot> slots = new ConcurrentHashMap<>();

    boolean register(String id) {
        if (id == null || id.isEmpty() || slots.size() >= MAX) return false;
        return slots.putIfAbsent(id, new Slot()) == null;
    }

    boolean deliver(String id, Object value) {
        if (id == null || value == null) return false;
        Slot s = slots.get(id);
        if (s == null) return false;
        synchronized (s) {
            if (s.done) return false;
            s.done = true;
            return s.queue.offer(value);
        }
    }

    Object await(String id, long timeoutMs) throws InterruptedException {
        Slot s = slots.get(id);
        if (s == null) return null;
        return s.queue.poll(timeoutMs, TimeUnit.MILLISECONDS);
    }

    boolean cancel(String id) {
        return id != null && slots.remove(id) != null;
    }
}
