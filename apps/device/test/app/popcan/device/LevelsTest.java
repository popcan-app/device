package app.popcan.device;

import java.util.List;

public final class LevelsTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (!got.equals(want)) {
            failures++;
            System.out.println("FAIL " + what + ": got " + got + ", want " + want);
        }
    }

    public static void main(String[] args) {
        String[][] cases = {
            {"camera", "-", "granted", "use"},
            {"camera", "-", "granted oneTime", "ask"},
            {"camera", "-", "", "ask"},
            {"camera", "-", "userFixed", "deny"},
            {"camera", "-", "granted userFixed", "use"},
            {"mic", "-", "granted", "use"},
            {"location", "bg", "granted bgGranted", "allow"},
            {"location", "bg", "granted", "use"},
            {"location", "-", "granted", "use"},
            {"location", "bg", "oneTime", "ask"},
            {"location", "bg", "userFixed", "deny"},
            {"contacts", "-", "granted", "allow"},
            {"contacts", "-", "", "ask"},
            {"contacts", "-", "userFixed", "deny"},
            {"notifications", "-", "granted oneTime", "ask"},
        };
        for (String[] c : cases) {
            String f = " " + c[2] + " ";
            String got = Levels.level(c[0], c[1].equals("bg"), f.contains(" granted "), f.contains(" bgGranted "), f.contains(" oneTime "), f.contains(" userFixed "));
            check(String.join("/", c), got, c[3]);
            check("choices " + String.join("/", c), Levels.choices(c[0], c[1].equals("bg")).contains(got), true);
        }
        check("camera choices", Levels.choices("camera", false), List.of("use", "ask", "deny"));
        check("location without background", Levels.choices("location", false), List.of("use", "ask", "deny"));
        check("location with background", Levels.choices("location", true), List.of("allow", "use", "ask", "deny"));
        check("sms choices", Levels.choices("sms", false), List.of("allow", "ask", "deny"));
        for (String group : new String[] {"camera", "location", "contacts"}) {
            for (String lv : Levels.choices(group, true)) {
                boolean granted = Levels.grants(lv);
                String back = Levels.level(group, group.equals("location"), granted, Levels.grantsBackground(lv), Levels.oneTime(group, lv), Levels.fixes(lv));
                check("round trip " + group + " " + lv, back, lv);
            }
        }
        check("ask on contacts is not one-time", Levels.oneTime("contacts", "ask"), false);
        check("ask on mic is one-time", Levels.oneTime("mic", "ask"), true);
        if (failures > 0) {
            System.out.println(failures + " failures");
            System.exit(1);
        }
        System.out.println("LevelsTest ok");
    }
}
