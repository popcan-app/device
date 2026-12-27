package app.popcan.device;

import java.util.ArrayList;
import java.util.List;

public final class ActiveDisplaysTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (!want.equals(got)) {
            failures++;
            System.out.println("FAIL " + what + ": got " + got + ", want " + want);
        }
    }

    public static void main(String[] args) {
        check("a boost of one display", ActiveDisplays.boost(71), "boost 71\n");
        check("a boost of every display", ActiveDisplays.boost(-1), "boost *\n");

        List<Integer> open = new ArrayList<>(List.of(71, 0, 71));
        List<String> sent = new ArrayList<>();
        Runnable first = ActiveDisplays.notice(() -> open.stream().mapToInt(i -> i), sent::add);
        first.run();
        check("each watched display once", sent.get(0), "streams 0,71\n");
        open.clear();
        first.run();
        check("a notice says what is open when it is sent", sent.get(1), "streams -\n");

        check("in the list", ActiveDisplays.has("0,71", 71), true);
        check("not in the list", ActiveDisplays.has("0,71", 7), false);
        check("nothing is active", ActiveDisplays.has("-", 0), false);
        check("everything is active", ActiveDisplays.has("*", 900), true);
        check("no list yet", ActiveDisplays.has("", 0), false);
        check("every display when only some are", ActiveDisplays.has("0", -1), false);
        check("every display", ActiveDisplays.has("*", -1), true);

        if (failures > 0) {
            System.out.println(failures + " failures");
            System.exit(1);
        }
        System.out.println("ActiveDisplaysTest ok");
    }
}
