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
                add(t, "user", new String[] {"username"}, TEXT, true);
                add(t, "pass", new String[] {"password"}, PASSWORD, false);
                add(t, "code", new String[] {hint}, type, false);
                same(t.codes(), List.of("code"), "the code goes to the field with the hint " + hint);
                same(t.usernames(), List.of("user"), "the user name stays in its own field beside " + hint);
                same(t.passwords(), List.of("pass"), "the password stays in its own field beside " + hint);
            }
        }

        AutofillTargets<String> user = new AutofillTargets<>();
        add(user, "user", new String[] {"username"}, TEXT, true);
        add(user, "pass", NONE, PASSWORD, false);
        same(user.codes(), List.of(), "a focused user name never takes the code");
        same(user.all(), List.of("user", "pass"), "a form without a code field offers its two fields");

        AutofillTargets<String> pass = new AutofillTargets<>();
        add(pass, "user", NONE, TEXT, false);
        add(pass, "pass", NONE, PASSWORD, true);
        same(pass.codes(), List.of(), "a focused password never takes the code");

        AutofillTargets<String> lone = new AutofillTargets<>();
        add(lone, "number", NONE, NUMBER, true);
        same(lone.codes(), List.of("number"), "a focused field nobody else takes gets the code");
        same(lone.all(), List.of("number"), "and it is offered");

        AutofillTargets<String> web = new AutofillTargets<>();
        add(web, "user", new String[] {"email"}, 0, false);
        add(web, "pass", new String[] {"current-password"}, 0, false);
        same(web.passwords(), List.of("pass"), "a web page's current-password is a password");

        AutofillTargets<String> nulls = new AutofillTargets<>();
        add(nulls, "a", new String[] {null}, 0, false);
        add(nulls, "b", new String[0], 0, false);
        same(nulls.all(), List.of(), "empty hints never crash");

        for (String hint : new String[] {"postalCode", "personName", "name", "postalAddress", "search", "creditCardNumber", "creditCardSecurityCode", "phone"}) {
            for (int type : new int[] {TEXT, NUMBER, NUMBER_PASSWORD, PASSWORD}) {
                AutofillTargets<String> t = new AutofillTargets<>();
                add(t, "user", NONE, TEXT, false);
                add(t, "other", new String[] {hint}, type, true);
                add(t, "pass", NONE, PASSWORD, false);
                same(t.all(), List.of("user", "pass"), "a field hinted " + hint + " with type " + type + " gets nothing");
                same(t.usernames(), List.of("user"), "the user name goes past the field hinted " + hint);
            }
        }
        for (int type : new int[] {PERSON_NAME, POSTAL_ADDRESS, FILTER, URI, SUBJECT, MESSAGE}) {
            AutofillTargets<String> t = new AutofillTargets<>();
            add(t, "user", NONE, TEXT, false);
            add(t, "other", NONE, type, true);
            add(t, "pass", NONE, PASSWORD, false);
            same(t.all(), List.of("user", "pass"), "a text field with type " + type + " gets nothing");
            AutofillTargets<String> alone = new AutofillTargets<>();
            add(alone, "other", NONE, type, true);
            same(alone.all(), List.of(), "nor does it alone");
        }

        AutofillTargets<String> named = new AutofillTargets<>();
        add(named, "user", new String[] {"username"}, TEXT, true);
        add(named, "company", NONE, TEXT, false);
        add(named, "pass", NONE, PASSWORD, false);
        same(named.usernames(), List.of("user"), "a named user name leaves the plain fields alone");

        AutofillTargets<String> mail = new AutofillTargets<>();
        add(mail, "mail", NONE, EMAIL, false);
        add(mail, "city", NONE, TEXT, false);
        add(mail, "pass", NONE, PASSWORD, false);
        same(mail.usernames(), List.of("mail"), "a field for a mail address is the user name");

        AutofillTargets<String> several = new AutofillTargets<>();
        add(several, "search", NONE, TEXT, false);
        add(several, "user", NONE, TEXT, false);
        add(several, "pass", NONE, PASSWORD, false);
        add(several, "city", NONE, TEXT, true);
        same(several.all(), List.of("user", "pass"), "only the plain field right before the password is the user name");

        for (String[] says : new String[][] {{"off", ""}, {"Off"}, {"false"}, {"nope"}, {"webauthn"}, {"section-login"}}) {
            AutofillTargets<String> off = new AutofillTargets<>();
            add(off, "user", says, TEXT, true);
            add(off, "pass", says, PASSWORD, false);
            same(off.usernames(), List.of("user"), "the hint " + says[0] + " says nothing about a plain field");
            same(off.passwords(), List.of("pass"), "nor about a password field");
        }
        AutofillTargets<String> section = new AutofillTargets<>();
        add(section, "zip", new String[] {"section-login", "postal-code"}, TEXT, true);
        same(section.all(), List.of(), "one hint for something else is enough");

        AutofillTargets<String> hinted = new AutofillTargets<>();
        add(hinted, "user", new String[] {"section-login", "username"}, TEXT, true);
        add(hinted, "code", new String[] {null, "username", "emailOTPCode"}, TEXT, false);
        same(hinted.hint("user"), "username", "the server hears what a field was taken for");
        same(hinted.hint("code"), "one-time-code", "also of a code");
        same(hinted.hint("pass"), "", "a field that is not shown asks for nothing");
        add(hinted, "new", new String[] {"new-password"}, PASSWORD, false);
        same(hinted.hint("new"), "", "nor does one for a new password");

        AutofillTargets<String> reversed = new AutofillTargets<>();
        add(reversed, "pass", NONE, PASSWORD, false);
        add(reversed, "user", NONE, TEXT, true);
        same(reversed.usernames(), List.of("user"), "the only plain field is the user name wherever the layout lists it");

        AutofillTargets<String> step = new AutofillTargets<>();
        add(step, "user", NONE, TEXT, true);
        same(step.all(), List.of("user"), "a first step with one plain field gets the user name");

        AutofillTargets<String> contact = new AutofillTargets<>();
        add(contact, "first", NONE, TEXT, false);
        add(contact, "last", NONE, TEXT, true);
        add(contact, "city", NONE, TEXT, false);
        same(contact.usernames(), List.of("last"), "without a password at most the focused plain field");

        AutofillTargets<String> visible = new AutofillTargets<>();
        add(visible, "user", new String[] {"username"}, 0x91, true);
        add(visible, "pass", new String[] {"password"}, PASSWORD, false);
        same(visible.usernames(), List.of("user"), "the hint counts more than the type");

        same(AutofillTargets.part("850453", 2, 6), "0", "a box for each digit gets its own");
        same(AutofillTargets.part("850453", 0, 1), "850453", "one field gets the whole code");
        same(AutofillTargets.part("850453", 1, 2), "850453", "fields that are no boxes for the digits get the whole code");

        if (failures > 0) System.exit(1);
    }

    private static void add(AutofillTargets<String> t, String id, String[] hints, int inputType, boolean focused) {
        AutofillTargets.Shape s = new AutofillTargets.Shape();
        s.hints = hints;
        s.inputType = inputType;
        s.focused = focused;
        t.add(id, s);
    }

    private static void same(Object got, Object want, String what) {
        if (got.equals(want)) return;
        failures++;
        System.err.println(what + ": got " + got + ", want " + want);
    }
}
