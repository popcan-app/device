package app.popcan.device;

import java.util.List;

public final class PlatformAppsTest {
    private static int failures;

    private static void check(String what, boolean refused, String shared, List<String> signers, List<String> platform) {
        if ((PlatformApps.refusal(shared, signers, platform) != null) == refused) return;
        failures++;
        System.out.println(what + ": want refused " + refused);
    }

    public static void main(String[] args) {
        List<String> platform = List.of("aa");
        check("an ordinary app", false, null, List.of("bb"), platform);
        check("apps sharing a user of their own", false, "org.example.shared", List.of("bb"), platform);
        check("a name that only looks alike", false, "org.android.uid.system", List.of("bb"), platform);
        check("the platform's key", true, null, List.of("aa"), platform);
        check("the platform's key among several or in the past", true, null, List.of("bb", "aa"), platform);
        check("the system's user", true, "android.uid.system", List.of("bb"), platform);
        check("the phone's user", true, "android.uid.phone", List.of("aa"), platform);
        check("nothing to compare with", true, null, List.of("bb"), List.of());
        if (failures > 0) System.exit(1);
        System.out.println("PlatformAppsTest ok");
    }
}
