package app.popcan.device;

import java.util.List;
import java.util.function.Predicate;

public final class StartVerdictTest {
    private static final String APP = "com.example.bank", SIDE = APP + ":side";
    private static final int QUIT = 1, SIGNAL = 2, MEMORY = 3, CRASH = 4, STOPPED = 10;
    private static final long BEGAN = 1_000_000;
    private static int failures;

    private static void same(String what, Object got, Object want) {
        if (java.util.Objects.equals(got, want)) return;
        failures++;
        System.out.println("FAIL " + what + ": got " + got + ", want " + want);
    }

    private static StartVerdict.Exit exit(long after, String process, int reason) {
        return new StartVerdict.Exit(BEGAN + after, process, 7, reason, 100, 0);
    }

    private interface Life {
        boolean alive(long ms);
    }

    /** What a start says, as "<ms>:<step>" of every step but WAIT. */
    private static String run(Life life, StartVerdict.Exit... exits) {
        return run(-1, life, exits);
    }

    private static String touched(long at, int reason) {
        return run(at, t -> t < 6000, exit(6000, APP, reason));
    }

    private static String run(long touch, Life life, StartVerdict.Exit... exits) {
        StartVerdict v = new StartVerdict(BEGAN, 0, APP, null);
        StringBuilder out = new StringBuilder();
        for (long t = 250; t <= 30000; t += 250) {
            if (t == touch) v.touched(BEGAN + t);
            List<StartVerdict.Exit> known = new java.util.ArrayList<>();
            for (StartVerdict.Exit e : exits) if (e.at <= BEGAN + t) known.add(e);
            StartVerdict.Step s = v.step(t, life.alive(t), known);
            if (s == StartVerdict.Step.WAIT) continue;
            out.append(t).append(':').append(s).append(' ');
            if (s != StartVerdict.Step.STARTED) return out.toString().trim();
        }
        return out.append("never over").toString();
    }

    private static boolean passedOn(int task, int activities, String top, int... brought) {
        StartVerdict v = new StartVerdict(BEGAN, 0, APP, new StartVerdict.Front(119, 1, "a/.Main"));
        for (int b : brought) v.brought(b);
        return v.passedOn(new StartVerdict.Front(task, activities, top));
    }

    public static void main(String[] args) {
        same("an app that stays", run(t -> t > 400), "1500:STARTED 15000:OVER");
        same("one that crashes at once", run(t -> false, exit(50, APP, CRASH)), "3250:CLOSED");
        same("one that ends itself after 6 s", run(t -> t < 6000, exit(6000, APP, QUIT)), "1250:STARTED 9000:CLOSED");
        same("one that needs 5 s for its first process", run(t -> t > 5000), "6250:STARTED 15000:OVER");
        same("one that starts itself again", run(t -> t < 500 || t > 2500, exit(500, APP, SIGNAL)), "3750:STARTED 15000:OVER");
        same("one that ends twice", run(t -> t > 2000 && t < 2600, exit(50, APP, CRASH), exit(2600, APP, CRASH)), "5750:CLOSED");
        same("an end at the last moment", run(t -> t < 14000, exit(14000, APP, CRASH)), "1250:STARTED 17000:CLOSED");
        same("a process beside it that ends", run(t -> true, exit(900, SIDE, CRASH)), "1250:STARTED 15000:OVER");
        same("one that only opens another app", run(t -> t < 800), "15000:OVER");
        same("one the owner stops", run(t -> t < 2000, exit(2000, APP, STOPPED)), "1250:STARTED 15000:OVER");
        same("one the owner closes after a part of it failed", run(t -> t < 8000, exit(2000, SIDE, CRASH), exit(8000, APP, STOPPED)), "1250:STARTED 15000:OVER");
        same("the end of the run before", run(t -> false, exit(-20, APP, CRASH)), "15000:OVER");

        StartVerdict v = new StartVerdict(BEGAN, 0, APP, null);
        StartVerdict.Exit first = exit(50, APP, CRASH), second = exit(90, SIDE, QUIT);
        same("the process that was started counts", v.exit(List.of(second, first)), first);
        same("another one when it is alone", v.exit(List.of(second)), second);
        same("one that waited in the background", v.exit(List.of(new StartVerdict.Exit(BEGAN + 9, APP, 7, MEMORY, 400, 0))), null);

        same("one that leaves when it is told to", touched(5000, QUIT), "1250:STARTED 15000:OVER");
        same("one that kills itself when it is told to", touched(5000, SIGNAL), "1250:STARTED 15000:OVER");
        same("one that fails after a touch", touched(5000, CRASH), "1250:STARTED 9000:CLOSED");
        same("a touch after its end", touched(6250, QUIT), "1250:STARTED 9000:CLOSED");
        same("a touch before it was there", touched(500, QUIT), "1250:STARTED 9000:CLOSED");

        same("back to what was there", passedOn(119, 1, "a/.Main"), false);
        same("another task", passedOn(120, 1, "a/.Main"), true);
        same("one more screen in what was there", passedOn(119, 2, "a/.Main"), true);
        same("another screen in what was there", passedOn(119, 1, "a/.Page"), true);
        same("what was there, opened by it", passedOn(119, 1, "a/.Main", 119), true);
        same("something else opened, then back", passedOn(119, 1, "a/.Main", 118), false);
        same("opened from the home screen", new StartVerdict(BEGAN, 0, APP, null).passedOn(new StartVerdict.Front(119, 1, "a/.Main")), true);

        String log = "FATAL EXCEPTION: main\nProcess: com.example.bank, PID: 7\n"
                + "java.lang.RuntimeException: Unable to start: com.example.bank.Shield: mail me@example.com\n\tat android.app.ActivityThread.main(ActivityThread.java:1)\n"
                + "Caused by: com.example.bank.Shield: first line\njava.lang.Fake: second line\n\tat a.b.c(Unknown Source:1)\n\t... 9 more\n";
        List<String> chain = StartVerdict.chain(log);
        Predicate<String> android = c -> c.startsWith("java.") || c.startsWith("android.");
        same("the chain", chain, List.of("java.lang.RuntimeException", "com.example.bank.Shield"));
        same("the class to name", StartVerdict.error(chain, android), "com.example.bank.Shield");
        same("its own class", StartVerdict.own(chain, android), "com.example.bank.Shield");
        same("no header, no chain", StartVerdict.chain("com.example.bank.Shield: x"), List.of());
        List<String> plain = StartVerdict.chain("Process: a\njava.lang.RuntimeException: x\nCaused by: java.lang.IllegalStateException\n");
        same("the cause of a plain one", StartVerdict.error(plain, android), "java.lang.IllegalStateException");
        same("nothing of its own in it", StartVerdict.own(plain, android), null);
        same("a library is not the app", StartVerdict.own(List.of("kotlin.UninitializedPropertyAccessException"), android), null);
        same("nothing known", StartVerdict.error(List.of(), android), null);
        same("too long a name", StartVerdict.chain("Process: a\na." + "b".repeat(400) + ": x"), List.of());

        same("crash", StartVerdict.kind(CRASH, chain), "crash");
        same("missing", StartVerdict.kind(CRASH, List.of("java.lang.RuntimeException", "java.lang.UnsatisfiedLinkError")), "missing");
        same("memory", StartVerdict.kind(CRASH, List.of("java.lang.OutOfMemoryError")), "memory");
        same("low memory", StartVerdict.kind(MEMORY, List.of()), "memory");
        same("silent", StartVerdict.kind(6, List.of()), "silent");
        same("quit", StartVerdict.kind(QUIT, List.of()), "quit");
        same("ended", StartVerdict.kind(SIGNAL, List.of()), "ended");
        for (int reason : new int[] {8, 9, STOPPED, 11, 12, 13, 14, 15, 16}) same("reason " + reason, StartVerdict.kind(reason, List.of()), null);
        if (failures > 0) System.exit(1);
        System.out.println("StartVerdict ok");
    }
}
