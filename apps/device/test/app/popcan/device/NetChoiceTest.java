package app.popcan.device;

import java.util.Arrays;
import java.util.Set;

public final class NetChoiceTest {
    private static int failures;

    private static NetChoice c(String route, Boolean mitm, long until, Boolean dns, String decrypt) {
        return new NetChoice(route, mitm, until, dns, decrypt);
    }

    private static NetChoice route(String r) {
        return c(r, null, 0, null, null);
    }

    private static void check(String what, String want, NetChoice shared, String defRoute, NetChoice... members) {
        NetChoice g = NetChoice.strictest(shared, Arrays.asList(members), c(defRoute, false, 0, true, "always"));
        String got = g.route + " " + g.mitm + " " + g.mitmUntil + " " + g.dns + " " + g.decrypt;
        if (!got.equals(want)) {
            failures++;
            System.out.println("FAIL " + what + ": got " + got + ", want " + want);
        }
    }

    private static void orphaned(String key, Set<Integer> users, boolean want) {
        if (NetChoice.orphaned(key, users) != want) {
            failures++;
            System.out.println("FAIL " + key + " with users " + users + ": want orphaned " + want);
        }
    }

    public static void main(String[] args) {
        check("a routed package joins a direct uid", "pl false 0 true always", route("direct"), "direct", null, route("pl"));
        check("a direct package joins a routed uid", "pl false 0 true always", route("pl"), "direct", null, route("direct"));
        check("the uid's route wins over another route", "pl false 0 true always", route("pl"), "direct", route("de"));
        check("a direct package beside one on the default route", "de false 0 true always", null, "de", null, route("direct"));
        check("the only package is direct", "direct false 0 true always", null, "de", route("direct"));
        check("a uid without a route of its own follows the default", "de false 0 true always", c(null, false, 0, null, null), "de", route("direct"));
        check("mitm wins", "direct true 0 true always", c("direct", false, 0, false, "window"), "direct", c(null, true, 0, true, "always"));
        check("the later end of mitm wins", "direct true 9 false window", c("direct", true, 5, false, "window"), "direct", c(null, true, 9, false, "window"));
        check("mitm without an end wins", "direct true 0 false window", c("direct", true, 5, false, "window"), "direct", c(null, true, 0, false, "window"));
        orphaned("10:com.example.app", Set.of(0), true);
        orphaned("10:shared:android.media", Set.of(0, 11), true);
        orphaned("10:com.example.app", Set.of(0, 10), false);
        orphaned("10:com.example.app", null, false);
        orphaned("com.example.app", Set.of(0), false);
        orphaned("shared:android.media", Set.of(0), false);
        if (failures > 0) System.exit(1);
        System.out.println("NetChoiceTest ok");
    }
}
