package app.popcan.device;

import java.util.Arrays;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/** What keeps an app open when its work is over: what the owner sees, hears or waits for, and what the phone stands on. */
final class PlatformClose {
    private static final String CHROMIUM = "org.chromium.chrome";
    private static final int FIRST_APP = 10000, PER_USER = 100000;

    private PlatformClose() {}

    static final class Task {
        final int display, user;
        final boolean shown;
        final Set<String> packages;

        /** shown: in front on its display or visible beside what is. */
        Task(int display, int user, boolean shown, String... packages) {
            this.display = display;
            this.user = user;
            this.shown = shown;
            this.packages = new HashSet<>(Arrays.asList(packages));
        }
    }

    /** The uids carry the user; home and keyboards are those of the user asked about. */
    static final class Seen {
        Set<Integer> watched = Set.of(), playing = Set.of(), recording = Set.of(), calling = Set.of(), services = Set.of();
        List<Task> tasks = List.of();
        boolean talking;
        String dialer;
        Set<String> home = Set.of(), keyboards = Set.of();
    }

    interface Look {
        Seen now() throws Exception;
    }

    interface Thaw {
        void run() throws Exception;
    }

    static String refusal(String pkg, int user, int uid, String own) {
        if (pkg.equals(own)) return "the system app can't do that to itself";
        if (uid % PER_USER < FIRST_APP) return "cannot close system package " + pkg;
        if (user == 0 && pkg.equals(CHROMIUM)) return "the browser's windows are closed with browser.close";
        return null;
    }

    static String kept(String pkg, int user, int uid, Seen s) {
        for (Task t : s.tasks) if (t.shown && t.user == user && s.watched.contains(t.display) && t.packages.contains(pkg)) return "front";
        boolean sounds = s.playing.contains(uid);
        if (s.calling.contains(uid) || s.talking && (sounds || s.recording.contains(uid) || pkg.equals(s.dialer))) return "call";
        if (sounds) return "playing";
        if (s.services.contains(uid)) return "service";
        if (s.home.contains(pkg)) return "home";
        return s.keyboards.contains(pkg) ? "keyboard" : null;
    }

    /** Android goes on waiting for a process that ends before it reported, and later takes down whatever was opened meanwhile. */
    static boolean starting(String pkg, int user, List<Task> tasks, boolean running) {
        if (running) return false;
        for (Task t : tasks) if (t.shown && t.user == user && t.packages.contains(pkg)) return true;
        return false;
    }

    /** Asks again after the thaw, which takes long enough for the app to come to the front, to ring or to play. */
    static String keptTwice(String pkg, int user, int uid, Look look, Thaw thaw) throws Exception {
        String kept = kept(pkg, user, uid, look.now());
        if (kept != null) return kept;
        thaw.run();
        return kept(pkg, user, uid, look.now());
    }

    /** The packages of Android's list of input methods: pkg/.Name;subtype;subtype:pkg/.Name. */
    static Set<String> keyboards(String enabled) {
        Set<String> out = new HashSet<>();
        for (String id : (enabled == null ? "" : enabled).split(":")) if (id.indexOf('/') > 0) out.add(id.substring(0, id.indexOf('/')));
        return out;
    }
}
