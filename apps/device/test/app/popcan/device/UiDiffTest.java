package app.popcan.device;

import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;

public final class UiDiffTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (got == null ? want != null : !got.equals(want)) {
            failures++;
            System.out.println("FAIL " + what + ": got " + got + ", want " + want);
        }
    }

    private static Map<String, String> tree(String... kv) {
        Map<String, String> m = new LinkedHashMap<>();
        for (int i = 0; i < kv.length; i += 2) m.put(kv[i], kv[i + 1]);
        return m;
    }

    public static void main(String[] args) {
        check("source id", UiIds.source(42, 0x0000000500000003L), "w42:500000003");
        check("source id of a plain view", UiIds.source(7, 12), "w7:c");
        check("undefined source id", UiIds.source(7, UiIds.UNDEFINED), null);
        check("no source id", UiIds.source(7, -1), null);

        String a = UiIds.fallback(3, "w3:1", UiIds.sibling("android.widget.TextView", "app:id/title"), 0);
        check("fallback is stable", UiIds.fallback(3, "w3:1", UiIds.sibling("android.widget.TextView", "app:id/title"), 0), a);
        check("fallback prefix", a.startsWith("w3:h"), true);
        check("fallback differs by ordinal", a.equals(UiIds.fallback(3, "w3:1", UiIds.sibling("android.widget.TextView", "app:id/title"), 1)), false);
        check("fallback differs by parent", a.equals(UiIds.fallback(3, "w3:2", UiIds.sibling("android.widget.TextView", "app:id/title"), 0)), false);
        check("fallback differs by window", a.equals(UiIds.fallback(4, "w3:1", UiIds.sibling("android.widget.TextView", "app:id/title"), 0)), false);
        check("fallback differs by class", a.equals(UiIds.fallback(3, "w3:1", UiIds.sibling("android.widget.Button", "app:id/title"), 0)), false);
        check("sibling of nulls", UiIds.sibling(null, null), "|");

        Set<String> seen = new HashSet<>();
        check("first is kept", UiIds.unique("w1:a", seen), "w1:a");
        check("second gets a suffix", UiIds.unique("w1:a", seen), "w1:a~2");
        check("third gets the next", UiIds.unique("w1:a", seen), "w1:a~3");

        check("window of id", UiIds.window("w42:500000003"), 42);
        check("window of fallback", UiIds.window("w3:h1f"), 3);
        check("window of a ref-less string", UiIds.window("42:1"), -1);
        check("window without node", UiIds.window("w42:"), -1);
        check("window of garbage", UiIds.window("wx:1"), -1);
        check("window of null", UiIds.window(null), -1);

        Map<String, String> before = tree("w1:1", "{root}", "w1:2", "{a}", "w1:3", "{b}");
        UiDiff d = UiDiff.of(before, tree("w1:1", "{root}", "w1:2", "{a*}", "w1:4", "{c}"));
        check("added", d.added, List.of("w1:4"));
        check("removed", d.removed, List.of("w1:3"));
        check("changed", d.changed, List.of("w1:2"));
        check("not empty", d.empty(), false);
        check("same tree is empty", UiDiff.of(before, tree("w1:1", "{root}", "w1:2", "{a}", "w1:3", "{b}")).empty(), true);
        check("added in order", UiDiff.of(tree(), tree("w1:9", "x", "w1:1", "y")).added, List.of("w1:9", "w1:1"));

        Map<String, String> big = new LinkedHashMap<>(), all = new LinkedHashMap<>();
        for (int i = 0; i < 100; i++) {
            big.put("w1:" + i, "old");
            all.put("w1:" + i, i < 80 ? "new" : "old");
        }
        check("80 of 100 changed: snapshot", UiDiff.of(big, all).largerThanSnapshot(all.size()), true);
        all.clear();
        for (int i = 0; i < 100; i++) all.put("w1:" + i, i < 10 ? "new" : "old");
        check("10 of 100 changed: delta", UiDiff.of(big, all).largerThanSnapshot(all.size()), false);
        check("only removals: delta", UiDiff.of(big, tree()).largerThanSnapshot(0), false);

        check("default throttle", UiDiff.throttle(0), 200);
        check("throttle floor", UiDiff.throttle(10), 100);
        check("throttle cap", UiDiff.throttle(5000), 300);
        check("throttle kept", UiDiff.throttle(150), 150);

        check("text", InputTypes.name(0x1), "text");
        check("email", InputTypes.name(0x21), "email");
        check("web email", InputTypes.name(0xd1), "email");
        check("password", InputTypes.name(0x81), "password");
        check("web password", InputTypes.name(0xe1), "password");
        check("visible password", InputTypes.name(0x91), "visiblePassword");
        check("uri", InputTypes.name(0x11), "uri");
        check("number", InputTypes.name(0x2), "number");
        check("signed decimal", InputTypes.name(0x3002), "decimal");
        check("number password", InputTypes.name(0x12), "numberPassword");
        check("phone", InputTypes.name(0x3), "phone");
        check("date", InputTypes.name(0x14), "date");
        check("time", InputTypes.name(0x24), "time");
        check("datetime", InputTypes.name(0x4), "datetime");
        check("none", InputTypes.name(0), null);
        check("multi-line", InputTypes.multiLine(0x20001), true);
        check("single line", InputTypes.multiLine(0x1), false);
        check("multi-line flag outside text", InputTypes.multiLine(0x20002), false);
        check("password is secret", InputTypes.secret(0x81), true);
        check("pin is secret", InputTypes.secret(0x12), true);
        check("visible password is secret", InputTypes.secret(0x91), true);
        check("email is not secret", InputTypes.secret(0x21), false);

        if (failures > 0) System.exit(1);
        System.out.println("UiDiff ok");
    }
}
