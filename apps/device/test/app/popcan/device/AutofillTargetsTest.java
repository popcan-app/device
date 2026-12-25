package app.popcan.device;

import java.util.List;

public final class AutofillTargetsTest {
    private static final int TEXT = 1, NUMBER = 2, PASSWORD = 0x81, NUMBER_PASSWORD = 0x12;
    private static final int EMAIL = 0x21, PERSON_NAME = 0x61, POSTAL_ADDRESS = 0x71, FILTER = 0xb1, URI = 0x11, SUBJECT = 0x31, MESSAGE = 0x51;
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
                same(t.usernames(), List.of("user"), "the user name stays in its own field beside " + hint);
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

        for (String hint : new String[] {"postalCode", "personName", "name", "postalAddress", "search", "creditCardNumber", "creditCardSecurityCode", "phone"}) {
            for (int type : new int[] {TEXT, NUMBER, NUMBER_PASSWORD, PASSWORD}) {
                AutofillTargets<String> t = new AutofillTargets<>();
                t.add("user", NONE, TEXT, false);
                t.add("other", new String[] {hint}, type, true);
                t.add("pass", NONE, PASSWORD, false);
                same(t.all(), List.of("user", "pass"), "a field hinted " + hint + " with type " + type + " gets nothing");
                same(t.usernames(), List.of("user"), "the user name goes past the field hinted " + hint);
            }
        }
        for (int type : new int[] {PERSON_NAME, POSTAL_ADDRESS, FILTER, URI, SUBJECT, MESSAGE}) {
            AutofillTargets<String> t = new AutofillTargets<>();
            t.add("user", NONE, TEXT, false);
            t.add("other", NONE, type, true);
            t.add("pass", NONE, PASSWORD, false);
            same(t.all(), List.of("user", "pass"), "a text field with type " + type + " gets nothing");
            AutofillTargets<String> alone = new AutofillTargets<>();
            alone.add("other", NONE, type, true);
            same(alone.all(), List.of(), "nor does it alone");
        }

        AutofillTargets<String> named = new AutofillTargets<>();
        named.add("user", new String[] {"username"}, TEXT, true);
        named.add("company", NONE, TEXT, false);
        named.add("pass", NONE, PASSWORD, false);
        same(named.usernames(), List.of("user"), "a named user name leaves the plain fields alone");

        AutofillTargets<String> mail = new AutofillTargets<>();
        mail.add("mail", NONE, EMAIL, false);
        mail.add("city", NONE, TEXT, false);
        mail.add("pass", NONE, PASSWORD, false);
        same(mail.usernames(), List.of("mail"), "a field for a mail address is the user name");

        AutofillTargets<String> several = new AutofillTargets<>();
        several.add("search", NONE, TEXT, false);
        several.add("user", NONE, TEXT, false);
        several.add("pass", NONE, PASSWORD, false);
        several.add("city", NONE, TEXT, true);
        same(several.all(), List.of("user", "pass"), "only the plain field right before the password is the user name");

        for (String[] says : new String[][] {{"off", ""}, {"Off"}, {"false"}, {"nope"}, {"webauthn"}, {"section-login"}}) {
            AutofillTargets<String> off = new AutofillTargets<>();
            off.add("user", says, TEXT, true);
            off.add("pass", says, PASSWORD, false);
            same(off.usernames(), List.of("user"), "the hint " + says[0] + " says nothing about a plain field");
            same(off.passwords, List.of("pass"), "nor about a password field");
        }
        AutofillTargets<String> section = new AutofillTargets<>();
        section.add("zip", new String[] {"section-login", "postal-code"}, TEXT, true);
        same(section.all(), List.of(), "one hint for something else is enough");

        AutofillTargets<String> reversed = new AutofillTargets<>();
        reversed.add("pass", NONE, PASSWORD, false);
        reversed.add("user", NONE, TEXT, true);
        same(reversed.usernames(), List.of("user"), "the only plain field is the user name wherever the layout lists it");

        AutofillTargets<String> step = new AutofillTargets<>();
        step.add("user", NONE, TEXT, true);
        same(step.all(), List.of("user"), "a first step with one plain field gets the user name");

        AutofillTargets<String> contact = new AutofillTargets<>();
        contact.add("first", NONE, TEXT, false);
        contact.add("last", NONE, TEXT, true);
        contact.add("city", NONE, TEXT, false);
        same(contact.usernames(), List.of("last"), "without a password at most the focused plain field");

        AutofillTargets<String> visible = new AutofillTargets<>();
        visible.add("user", new String[] {"username"}, 0x91, true);
        visible.add("pass", new String[] {"password"}, PASSWORD, false);
        same(visible.usernames(), List.of("user"), "the hint counts more than the type");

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
