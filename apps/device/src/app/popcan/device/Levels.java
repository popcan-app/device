package app.popcan.device;

import java.util.List;
import java.util.Set;

final class Levels {
    static final String ALLOW = "allow", USE = "use", ASK = "ask", DENY = "deny";
    private static final Set<String> WHILE_IN_USE = Set.of("camera", "mic", "location");

    private Levels() {}

    static List<String> choices(String group, boolean background) {
        if (group.equals("camera") || group.equals("mic")) return List.of(USE, ASK, DENY);
        if (group.equals("location")) return background ? List.of(ALLOW, USE, ASK, DENY) : List.of(USE, ASK, DENY);
        return List.of(ALLOW, ASK, DENY);
    }

    static String level(String group, boolean background, boolean granted, boolean backgroundGranted, boolean oneTime, boolean userFixed) {
        if (granted && !oneTime) {
            if (background) return backgroundGranted ? ALLOW : USE;
            return WHILE_IN_USE.contains(group) ? USE : ALLOW;
        }
        return !granted && userFixed ? DENY : ASK;
    }

    static boolean grants(String level) {
        return level.equals(ALLOW) || level.equals(USE);
    }

    static boolean grantsBackground(String level) {
        return level.equals(ALLOW);
    }

    static boolean fixes(String level) {
        return level.equals(DENY);
    }

    static boolean oneTime(String group, String level) {
        return level.equals(ASK) && WHILE_IN_USE.contains(group);
    }
}
