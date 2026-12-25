package app.popcan.device;

import java.util.List;
import java.util.Set;

public final class ReachPolicyTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (got == null ? want != null : !got.equals(want)) {
            failures++;
            System.out.println("FAIL " + what + ": got " + got + ", want " + want);
        }
    }

    private static String show(ReachPolicy.Decision d) {
        return d.bridge + " " + d.reason + " " + d.pkg;
    }

    public static void main(String[] args) {
        Set<String> banks = Set.of("com.bank.app");
        check("off", show(ReachPolicy.decide("off", banks, List.of("org.example.chat"))), "false off null");
        check("hidden", show(ReachPolicy.decide("hidden", banks, List.of("org.example.chat"))), "false hidden null");
        check("visible", show(ReachPolicy.decide("visible", banks, List.of("org.example.chat"))), "true null null");
        check("visible with nothing in front", show(ReachPolicy.decide("visible", banks, List.of())), "true null null");
        check("visible with a bank in front", show(ReachPolicy.decide("visible", banks, List.of("app.popcan.device", "com.bank.app"))),
                "false excluded com.bank.app");
        check("excluded", ReachPolicy.excluded(banks, List.of("com.bank.app")), "com.bank.app");
        check("nothing excluded", ReachPolicy.excluded(banks, List.of("org.example.chat")), null);
        check("same decisions are equal", ReachPolicy.decide("visible", banks, List.of()).equals(ReachPolicy.decide("visible", Set.of(), List.of())), true);
        check("different decisions differ", ReachPolicy.decide("visible", banks, List.of()).equals(ReachPolicy.decide("off", banks, List.of())), false);

        for (String m : new String[] {"ui.tree", "ui.find", "ui.wait", "ui.act", "ui.scrollTo", "ui.capture", "ui.views", "ui.watch", "ui.subscribe", "ui.later"}) {
            check(m + " reads for an agent", ReachPolicy.readsScreen(m, true, false), true);
            check(m + " reads for the owner", ReachPolicy.readsScreen(m, false, false), true);
        }
        for (String m : new String[] {"web.pages", "web.text", "web.later"}) {
            check(m + " reads for an agent", ReachPolicy.readsScreen(m, true, false), true);
            check(m + " is the owner's own look", ReachPolicy.readsScreen(m, false, false), false);
        }
        for (String m : new String[] {"display.screenshot", "input.tap", "ime.commit", "ui.global", "a11y.set", "notifications.list"}) {
            check(m + " reads nothing", ReachPolicy.readsScreen(m, true, false), false);
        }
        for (String m : new String[] {"ui.watch", "ui.subscribe"}) check(m + " ends", ReachPolicy.readsScreen(m, false, true), false);
        check("a read can't call itself an end", ReachPolicy.readsScreen("ui.tree", true, true), true);

        check("after a native screen", ReachPolicy.idleMs(false, false), 300_000L);
        check("after a page", ReachPolicy.idleMs(true, false), 15_000L);
        check("with a bank in front", ReachPolicy.idleMs(false, true), 15_000L);

        check("modes", ReachPolicy.mode("hidden") && ReachPolicy.mode("visible") && ReachPolicy.mode("off"), true);
        check("bad mode", ReachPolicy.mode("on") || ReachPolicy.mode("device") || ReachPolicy.mode(null), false);
        check("package", ReachPolicy.validPackage("com.bank.app_2"), true);
        check("one segment", ReachPolicy.validPackage("android"), true);
        check("leading dot", ReachPolicy.validPackage(".com"), false);
        check("trailing dot", ReachPolicy.validPackage("com."), false);
        check("slash", ReachPolicy.validPackage("com/bank"), false);
        check("empty", ReachPolicy.validPackage(""), false);
        check("null", ReachPolicy.validPackage(null), false);
        check("too long", ReachPolicy.validPackage("a".repeat(256)), false);

        if (failures > 0) System.exit(1);
        System.out.println("ReachPolicy ok");
    }
}
