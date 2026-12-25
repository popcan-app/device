package app.popcan.device;

import java.util.List;

public final class AutofillTargetsTest {
    private static final int TEXT = 1, NUMBER = 2, PASSWORD = 0x81, NUMBER_PASSWORD = 0x12;
    private static final String[] NONE = null;
    private static int failures;

    public static void main(String[] args) {
        for (String hint : new String[] {"2faAppOTPCode", "emailOTPCode", "smsOTPCode", "smsOTPCode1", "otp", "one-time-code", "ONE-TIME-CODE"}) {
            for (int type : new int[] {TEXT, NUMBER, NUMBER_PASSWORD}) {
                AutofillTargets<String> t = new AutofillTargets<>();
                t.add("user", new String[] {"username"}, TEXT, true);
                t.add("pass", new String[] {"password"}, PASSWORD, false);
                t.add("code", new String[] {hint}, type, false);
                same(t.codes(), List.of("code"), "the code goes to the field with the hint " + hint);
                same(t.usernames, List.of("user"), "the user name stays in its own field beside " + hint);
                same(t.passwords, List.of("pass"), "the password stays in its own field beside " + hint);
            }
        }

        AutofillTargets<String> user = new AutofillTargets<>();
        user.add("user", new String[] {"username"}, TEXT, true);
        user.add("pass", NONE, PASSWORD, false);
        same(user.codes(), List.of(), "a focused user name never takes the code");
        same(user.all(), List.of("user", "pass"), "a form without a code field offers its two fields");

        AutofillTargets<String> pass = new AutofillTargets<>();
        pass.add("user", NONE, TEXT, false);
        pass.add("pass", NONE, PASSWORD, true);
        same(pass.codes(), List.of(), "a focused password never takes the code");

        AutofillTargets<String> lone = new AutofillTargets<>();
        lone.add("number", NONE, NUMBER, true);
        same(lone.codes(), List.of("number"), "a focused field nobody else takes gets the code");
        same(lone.all(), List.of("number"), "and it is offered");

        AutofillTargets<String> web = new AutofillTargets<>();
        web.add("user", new String[] {"email"}, 0, false);
        web.add("pass", new String[] {"current-password"}, 0, false);
        same(web.passwords, List.of("pass"), "a web page's current-password is a password");

        AutofillTargets<String> nulls = new AutofillTargets<>();
        nulls.add("a", new String[] {null}, 0, false);
        nulls.add("b", new String[0], 0, false);
        same(nulls.all(), List.of(), "empty hints never crash");

        same(AutofillTargets.part("850453", 2, 6), "0", "a box for each digit gets its own");
        same(AutofillTargets.part("850453", 0, 1), "850453", "one field gets the whole code");
        same(AutofillTargets.part("850453", 1, 2), "850453", "fields that are no boxes for the digits get the whole code");

        same(AutofillTargets.hint(new String[] {null, "username", "emailOTPCode"}), "emailOTPCode", "the server hears of a code hint in any place");
        same(AutofillTargets.hint(new String[] {null, "username"}), "username", "the first hint is the one sent");
        same(AutofillTargets.hint(NONE), "", "no hint is an empty one");
        if (failures > 0) System.exit(1);
    }

    private static void same(Object got, Object want, String what) {
        if (got.equals(want)) return;
        failures++;
        System.err.println(what + ": got " + got + ", want " + want);
    }
}
