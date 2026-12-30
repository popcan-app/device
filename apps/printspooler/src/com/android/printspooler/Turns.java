package com.android.printspooler;

import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Whose turn it is: one job of an app at a time. A job that ended while the app still writes keeps the turn until the app
 * answered or its process is gone, because a WebView that is asked to write twice at once throws on the app's main thread.
 */
final class Turns<J> {
    enum Turn { NOW, LATER, FULL, STUCK }

    static final int WAITING = 8;
    static final long PATIENCE_MS = 120_000;

    private static final class App<J> {
        final ArrayDeque<J> line = new ArrayDeque<>();
        J now;
        long ended = -1;
    }

    private final Map<String, App<J>> apps = new HashMap<>();

    synchronized Turn enter(String app, J job, long at) {
        App<J> a = apps.computeIfAbsent(app, k -> new App<>());
        if (a.now == null) {
            a.now = job;
            return Turn.NOW;
        }
        if (a.ended >= 0 && at - a.ended >= PATIENCE_MS) return Turn.STUCK;
        if (a.line.size() >= WAITING) return Turn.FULL;
        a.line.add(job);
        return Turn.LATER;
    }

    synchronized boolean leave(String app, J job) {
        App<J> a = apps.get(app);
        return a != null && a.line.remove(job);
    }

    synchronized void ended(String app, J job, long at) {
        App<J> a = apps.get(app);
        if (a != null && job.equals(a.now)) a.ended = at;
    }

    /** Gives the turn on; the job that has it now, if any. */
    synchronized J free(String app, J job) {
        App<J> a = apps.get(app);
        if (a == null || !job.equals(a.now)) return null;
        a.ended = -1;
        a.now = a.line.poll();
        if (a.now == null) apps.remove(app);
        return a.now;
    }

    /** The jobs that waited long enough for an app that does not answer. */
    synchronized List<J> stuck(String app, J job) {
        App<J> a = apps.get(app);
        if (a == null || !job.equals(a.now) || a.ended < 0) return List.of();
        List<J> out = new ArrayList<>(a.line);
        a.line.clear();
        return out;
    }

    synchronized boolean idle() {
        return apps.isEmpty();
    }
}
