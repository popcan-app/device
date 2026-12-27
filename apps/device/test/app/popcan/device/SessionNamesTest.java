package app.popcan.device;

import java.util.Arrays;
import java.util.Collections;
import java.util.Map;
import java.util.Objects;

public final class SessionNamesTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (!Objects.equals(got, want)) {
            failures++;
            System.err.println(what + ": got " + got + ", want " + want);
        }
    }

    public static void main(String[] args) {
        check("a name", SessionNames.valid("work-2_b"), true);
        for (String bad : new String[] {"", "display_3", "a b", "../x", "abcdefghijklmnopqrstuvwxyz0123456"}) check("name " + bad, SessionNames.valid(bad), false);
        SessionNames n = new SessionNames(Map.of(), Collections.emptySet());
        check("the shared one", n.slot("", () -> "never"), "display_0");
        check("shared by its profile", n.name("display_0"), "");
        check("its own profile", n.slot("work", () -> "never"), "work");
        check("never the last used one", n.slot("default"), null);
        check("a profile of its own instead", n.slot("default", () -> "r_1"), "r_1");
        check("found by the name", n.name("r_1"), "default");
        n.remove("work");
        check("removed", n.name("work"), null);
        check("nothing opened since", n.slot("work"), null);
        check("an empty one under the old name", n.slot("work", () -> "r_2"), "r_2");
        check("stays", n.slot("work", () -> "r_3"), "r_2");
        SessionNames again = new SessionNames(n.moved(), n.removed());
        check("after a start", again.slot("work"), "r_2");
        again.remove("r_2");
        again.gone("work");
        check("files gone, name free", again.slot("work"), "work");
        check("the other still waits", again.removed(), Collections.singleton("r_2"));
        check("a display of before", again.name("display_7"), "display_7");
        try {
            again.remove("display_0");
            check("removing the shared one", "went through", "refused");
        } catch (IllegalArgumentException expected) {
        }
        check("sites", SessionNames.sites(Arrays.asList(".Shop.example", "www.shop.example", "a.b.other.test", ".notshop.example", "")),
                Arrays.asList("a.b.other.test", "notshop.example", "shop.example"));
        if (failures > 0) System.exit(1);
    }
}
