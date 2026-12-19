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
        Set<String> listed = Set.of("org.example.chat");
        Set<String> banks = Set.of("com.bank.app");
        check("off", show(ReachPolicy.decide("off", listed, banks, List.of("org.example.chat"))), "false off null");
        check("unknown mode is off", show(ReachPolicy.decide("on", listed, banks, List.of())), "false off null");
        check("device", show(ReachPolicy.decide("device", Set.of(), banks, List.of("org.example.chat"))), "true null null");
        check("device with nothing in front", show(ReachPolicy.decide("device", Set.of(), banks, List.of())), "true null null");
        check("device with a bank in front", show(ReachPolicy.decide("device", Set.of(), banks, List.of("app.popcan.device", "com.bank.app"))),
                "false excluded com.bank.app");
        check("apps with a listed app", show(ReachPolicy.decide("apps", listed, banks, List.of("app.popcan.device", "org.example.chat"))),
                "true null org.example.chat");
        check("apps without one", show(ReachPolicy.decide("apps", listed, banks, List.of("app.popcan.device"))), "false notListed null");
        check("an excluded app wins over a listed one", show(ReachPolicy.decide("apps", Set.of("com.bank.app", "org.example.chat"), banks,
                List.of("org.example.chat", "com.bank.app"))), "false excluded com.bank.app");
        check("excluded with mode off", ReachPolicy.excluded(banks, List.of("com.bank.app")), "com.bank.app");
        check("nothing excluded", ReachPolicy.excluded(banks, List.of("org.example.chat")), null);
        check("same decisions are equal", ReachPolicy.decide("device", Set.of(), banks, List.of()).equals(ReachPolicy.decide("device", Set.of(), Set.of(), List.of())), true);
        check("different decisions differ", ReachPolicy.decide("device", Set.of(), banks, List.of()).equals(ReachPolicy.decide("off", Set.of(), banks, List.of())), false);

        check("modes", ReachPolicy.mode("off") && ReachPolicy.mode("device") && ReachPolicy.mode("apps"), true);
        check("bad mode", ReachPolicy.mode("on") || ReachPolicy.mode(null), false);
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
