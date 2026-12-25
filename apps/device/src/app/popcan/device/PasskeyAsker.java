package app.popcan.device;

import java.util.HashSet;
import java.util.List;
import java.util.Set;

/** The app that waits for a passkey: its processes that were on the screen when the question came up. */
final class PasskeyAsker {
    static final String SELECTOR = "com.android.credentialmanager";
    private static final int FOREGROUND = 100, VISIBLE = 200;

    static final class Proc {
        final int pid, uid, importance;

        Proc(int pid, int uid, int importance) {
            this.pid = pid;
            this.uid = uid;
            this.importance = importance;
        }
    }

    static final class Task {
        final int id, user;
        final String base, action;

        Task(int id, int user, String base, String action) {
            this.id = id;
            this.user = user;
            this.base = base;
            this.action = action;
        }
    }

    private final int uid, user;
    private final Set<Integer> pids = new HashSet<>();
    private final Set<Integer> before = new HashSet<>();

    PasskeyAsker(int uid, List<Proc> procs, List<Task> tasks) {
        this.uid = uid;
        this.user = uid / 100_000;
        for (Proc p : procs) if (p.uid == uid && (p.importance == FOREGROUND || p.importance == VISIBLE)) pids.add(p.pid);
        if (pids.isEmpty()) for (Proc p : procs) if (p.uid == uid) pids.add(p.pid);
        for (Task t : tasks) before.add(t.id);
    }

    boolean waits(List<Proc> procs, List<Task> tasks) {
        for (Task t : tasks) if (!before.contains(t.id) && t.user == user && saysCancelled(t)) return false;
        for (Proc p : procs) if (p.uid == uid && pids.contains(p.pid)) return true;
        return false;
    }

    /** Android opens the selector without an action only to say that the app took its request back. */
    private static boolean saysCancelled(Task t) {
        return SELECTOR.equals(t.base) && (t.action == null || t.action.isEmpty());
    }
}
