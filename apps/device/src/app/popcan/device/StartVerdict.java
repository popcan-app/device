package app.popcan.device;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import java.util.function.Predicate;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** What one start of an app came to, from what Android says of its processes. Times are milliseconds. */
final class StartVerdict {
    static final int EVERY_MS = 250, SETTLED_MS = 1000, GONE_MS = 3000, WATCH_MS = 15000;
    static final int MAX_ERROR = 200;

    private static final int EXIT_SELF = 1, SIGNALED = 2, LOW_MEMORY = 3, CRASH = 4, CRASH_NATIVE = 5, ANR = 6, INITIALIZATION_FAILURE = 7;
    private static final int CACHED = 400;
    private static final Pattern THROWN = Pattern.compile("(?:Caused by: )?([A-Za-z_$][\\w$]*(?:\\.[A-Za-z_$][\\w$]*)+)(?::.*)?");
    private static final List<String> MISSING = List.of("java.lang.UnsatisfiedLinkError", "java.lang.NoClassDefFoundError",
            "java.lang.ClassNotFoundException", "android.content.res.Resources$NotFoundException");

    enum Step { WAIT, STARTED, CLOSED, OVER }

    static final class Exit {
        final long at;
        final String process;
        final int pid, reason, importance, status;

        Exit(long at, String process, int pid, int reason, int importance, int status) {
            this.at = at;
            this.process = process;
            this.pid = pid;
            this.reason = reason;
            this.importance = importance;
            this.status = status;
        }
    }

    /** The task in front of a display. */
    static final class Front {
        final int task, activities;
        final String top;

        Front(int task, int activities, String top) {
            this.task = task;
            this.activities = activities;
            this.top = top;
        }
    }

    final long began;
    private final long from;
    private final String process;
    private final Front before;
    private final Set<Integer> brought = new HashSet<>();
    private long alive = -1, gone = -1;
    private long touched = Long.MAX_VALUE;
    private boolean told;

    /** began is the clock of the exit records, from the one of step; before is what was in front, null for none. */
    StartVerdict(long began, long from, String process, Front before) {
        this.began = began;
        this.from = from;
        this.process = process;
        this.before = before;
    }

    Step step(long now, boolean shown, List<Exit> exits) {
        if (shown) {
            gone = -1;
            if (alive < 0) alive = now;
            if (!told && now - alive >= SETTLED_MS) {
                told = true;
                return Step.STARTED;
            }
        } else {
            alive = -1;
            if (gone < 0 && exit(exits) != null) gone = now;
            if (gone >= 0 && now - gone >= GONE_MS) return Step.CLOSED;
        }
        return gone < 0 && now - from >= WATCH_MS ? Step.OVER : Step.WAIT;
    }

    /** Somebody did something on the display. Before the app was there it can't be what the app ended by. */
    void touched(long at) {
        if (told) touched = Math.min(touched, at);
    }

    /** A start brought this task of another app to the front. */
    void brought(int task) {
        brought.add(task);
    }

    /** Whether the app opened what is in front now. When an app only goes away, what was there before comes back as it was. */
    boolean passedOn(Front now) {
        return before == null || now.task != before.task || brought.contains(now.task) || now.activities > before.activities || !now.top.equals(before.top);
    }

    /** The end that counts: of the process that was started, else of another one of the app. Null when it is no failure. */
    Exit exit(List<Exit> exits) {
        Exit best = null;
        for (Exit e : exits) {
            if (e.at >= began && (best == null || own(e) && !own(best) || own(e) == own(best) && e.at > best.at)) best = e;
        }
        if (best == null || best.importance == CACHED || kind(best.reason, List.of()) == null) return null;
        return itself(best.reason) && best.at >= touched ? null : best;
    }

    /** An end without an error, as of an app that was told to leave. */
    static boolean itself(int reason) {
        return reason == EXIT_SELF || reason == SIGNALED;
    }

    private boolean own(Exit e) {
        return e.process.equals(process);
    }

    /** Null for an end that is no failure: the owner, Android or an update stopped the app. */
    static String kind(int reason, List<String> chain) {
        switch (reason) {
            case CRASH:
                for (String c : chain) if (MISSING.contains(c)) return "missing";
                return chain.contains("java.lang.OutOfMemoryError") ? "memory" : "crash";
            case CRASH_NATIVE:
                return "crash";
            case LOW_MEMORY:
                return "memory";
            case ANR:
                return "silent";
            case EXIT_SELF:
                return "quit";
            case SIGNALED:
            case INITIALIZATION_FAILURE:
            case 0:
                return "ended";
            default:
                return null;
        }
    }

    static boolean crashed(int reason) {
        return reason == CRASH;
    }

    /** The exception classes of a crash as the log has it, the cause last. Their messages may hold personal data and stay behind. */
    static List<String> chain(String log) {
        List<String> out = new ArrayList<>();
        boolean header = false;
        for (String line : log.split("\n")) {
            if (line.startsWith("Process: ")) {
                header = true;
                out.clear();
                continue;
            }
            if (!header || !out.isEmpty() && !line.startsWith("Caused by: ")) continue;
            Matcher m = THROWN.matcher(line);
            if (m.matches() && m.group(1).length() <= MAX_ERROR && out.size() < 32) out.add(m.group(1));
        }
        return out;
    }

    /** The class to name: the last one that is not Android's or a common library's, else the cause. */
    static String error(List<String> chain, Predicate<String> platform) {
        String own = own(chain, platform);
        return own != null ? own : chain.isEmpty() ? null : chain.get(chain.size() - 1);
    }

    static String own(List<String> chain, Predicate<String> platform) {
        String own = null;
        for (String c : chain) if (!library(c) && !platform.test(c)) own = c;
        return own;
    }

    private static boolean library(String c) {
        return c.startsWith("kotlin.") || c.startsWith("kotlinx.") || c.startsWith("androidx.");
    }
}
