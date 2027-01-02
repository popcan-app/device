package app.popcan.device;

import java.util.List;
import java.util.Objects;
import java.util.Set;
import java.util.function.Consumer;

public final class PlatformCloseTest {
    private static final String APP = "org.example.app";
    private static final int UID = 10123, CLONE = 1010123;
    private static int failures;

    private static void same(String what, Object want, Object got) {
        if (Objects.equals(want, got)) return;
        failures++;
        System.out.println(what + ": want " + want + ", got " + got);
    }

    private static void kept(String what, String want, Consumer<PlatformClose.Seen> with) {
        kept(what, want, 0, UID, with);
    }

    private static void kept(String what, String want, int user, int uid, Consumer<PlatformClose.Seen> with) {
        PlatformClose.Seen s = new PlatformClose.Seen();
        with.accept(s);
        same(what, want, PlatformClose.kept(APP, user, uid, s));
    }

    private static PlatformClose.Task task(int display, int user, boolean shown, String... packages) {
        return new PlatformClose.Task(display, user, shown, packages);
    }

    private static void front(PlatformClose.Seen s, int watched, PlatformClose.Task... tasks) {
        s.watched = Set.of(watched);
        s.tasks = List.of(tasks);
    }

    private static void twice(String what, String want, String calls, PlatformClose.Seen... looks) throws Exception {
        StringBuilder did = new StringBuilder();
        int[] n = {0};
        String got = PlatformClose.keptTwice(APP, 0, UID, () -> {
            did.append("look ");
            return looks[n[0]++];
        }, () -> did.append("thaw "));
        same(what, want, got);
        same(what + ", in this order", calls, did.toString());
    }

    public static void main(String[] args) throws Exception {
        kept("nothing", null, s -> {});
        kept("in front where somebody looks", "front", s -> front(s, 0, task(0, 0, true, APP)));
        kept("its screen over another app's task", "front", s -> front(s, 0, task(0, 0, true, "org.example.other", APP)));
        kept("in front where nobody looks", null, s -> front(s, 0, task(5, 0, true, APP)));
        kept("behind another app", null, s -> front(s, 0, task(0, 0, true, "org.example.other"), task(0, 0, false, APP)));
        kept("the clone in front", null, s -> front(s, 0, task(0, 10, true, APP)));
        kept("the clone in front, asked about the clone", "front", 10, CLONE, s -> front(s, 0, task(0, 10, true, APP)));

        kept("a call in a notification", "call", s -> s.calling = Set.of(UID));
        kept("the clone's call", null, s -> s.calling = Set.of(CLONE));
        kept("heard while the phone is in a call", "call", s -> {
            s.talking = true;
            s.playing = Set.of(UID);
        });
        kept("listening while the phone is in a call", "call", s -> {
            s.talking = true;
            s.recording = Set.of(UID);
        });
        kept("the dialer in a call", "call", s -> {
            s.talking = true;
            s.dialer = APP;
        });
        kept("the dialer without a call", null, s -> s.dialer = APP);
        kept("another app's call", null, s -> {
            s.talking = true;
            s.playing = Set.of(10200);
        });
        kept("recording without a call", null, s -> s.recording = Set.of(UID));

        kept("playing", "playing", s -> s.playing = Set.of(UID));
        kept("the clone playing", null, s -> s.playing = Set.of(CLONE));
        kept("a foreground service", "service", s -> s.services = Set.of(UID));
        kept("the clone's foreground service", null, s -> s.services = Set.of(CLONE));
        kept("the main user's foreground service, asked about the clone", null, 10, CLONE, s -> s.services = Set.of(UID));
        kept("the home screen", "home", s -> s.home = Set.of(APP));
        kept("a keyboard", "keyboard", s -> s.keyboards = Set.of(APP));

        kept("everything at once", "front", s -> {
            all(s);
            front(s, 0, task(0, 0, true, APP));
        });
        kept("everything but in front", "call", PlatformCloseTest::all);
        kept("no call either", "playing", s -> {
            all(s);
            s.calling = Set.of();
        });
        kept("silent too", "service", s -> {
            all(s);
            s.calling = s.playing = Set.of();
        });
        kept("without a service", "home", s -> {
            all(s);
            s.calling = s.playing = s.services = Set.of();
        });

        PlatformClose.Seen quiet = new PlatformClose.Seen(), loud = new PlatformClose.Seen();
        loud.playing = Set.of(UID);
        twice("playing at once", "playing", "look ", loud);
        twice("playing since the thaw", "playing", "look thaw look ", quiet, loud);
        twice("quiet all along", null, "look thaw look ", quiet, quiet);

        List<PlatformClose.Task> front = List.of(new PlatformClose.Task(3, 0, true, APP, APP));
        same("no process yet", true, PlatformClose.starting(APP, 0, front, false));
        same("its process is up", false, PlatformClose.starting(APP, 0, front, true));
        same("another user's", false, PlatformClose.starting(APP, 10, front, false));
        same("another app's", false, PlatformClose.starting("c.d", 0, front, false));
        same("long gone behind another", false, PlatformClose.starting(APP, 0, List.of(new PlatformClose.Task(3, 0, false, APP, APP)), false));

        same("one keyboard", Set.of("a.b"), PlatformClose.keyboards("a.b/.Keys"));
        same("several with subtypes", Set.of("a.b", "c.d"), PlatformClose.keyboards("a.b/.Keys;12;-7:c.d/c.d.Ime"));
        same("none", Set.of(), PlatformClose.keyboards(null));
        same("an empty list", Set.of(), PlatformClose.keyboards(""));

        same("an app", false, refused(APP, 0, UID));
        same("its clone", false, refused(APP, 10, CLONE));
        same("Popcan's own", true, refused("app.popcan.device", 0, 10026));
        same("a system uid", true, refused("com.android.settings", 0, 1000));
        same("a system uid in a clone", true, refused("com.android.settings", 10, 1001000));
        same("the browser", true, refused("org.chromium.chrome", 0, 10050));
        same("the browser in a clone", false, refused("org.chromium.chrome", 10, 1010050));
        if (failures > 0) System.exit(1);
        System.out.println("PlatformCloseTest ok");
    }

    private static boolean refused(String pkg, int user, int uid) {
        return PlatformClose.refusal(pkg, user, uid, "app.popcan.device") != null;
    }

    private static void all(PlatformClose.Seen s) {
        s.calling = s.playing = s.services = Set.of(UID);
        s.home = s.keyboards = Set.of(APP);
    }
}
