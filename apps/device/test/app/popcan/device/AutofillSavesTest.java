package app.popcan.device;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

public final class AutofillSavesTest {
    private static final int TEXT = 1, PASSWORD = 0x81, PIN = 0x12;
    private static int failures;

    private static final class Form {
        final AutofillTargets<Integer> targets = new AutofillTargets<>();
        final Map<Integer, String> values = new HashMap<>();
        final String pkg, site;

        Form(String pkg, String site) {
            this.pkg = pkg;
            this.site = site;
        }

        Form web(String type, String name, String autocomplete, String value) {
            AutofillTargets.Shape s = new AutofillTargets.Shape();
            s.tag = "input";
            s.type = type;
            s.name = name;
            s.hints = autocomplete.isEmpty() ? null : new String[] {autocomplete};
            return add(s, value);
        }

        Form app(int inputType, String id, String value) {
            AutofillTargets.Shape s = new AutofillTargets.Shape();
            s.inputType = inputType;
            s.id = id;
            return add(s, value);
        }

        private Form add(AutofillTargets.Shape s, String value) {
            s.site = site;
            int id = values.size();
            targets.add(id, s);
            values.put(id, value);
            return this;
        }

        AutofillSaves.Screen<Integer> screen() {
            return new AutofillSaves.Screen<>(pkg, targets, values);
        }
    }

    private static Form page() {
        return new Form("browser", "https://shop.example");
    }

    private static Form app() {
        return new Form("com.shop", "");
    }

    private static void saved(String what, String want, Form... forms) {
        List<AutofillSaves.Screen<Integer>> screens = new ArrayList<>();
        for (Form f : forms) screens.add(f.screen());
        AutofillSaves.Login l = AutofillSaves.login(screens);
        same(l == null ? "nothing" : l.packageName + " " + l.site + " " + l.username + "/" + l.password, want, what);
    }

    public static void main(String[] args) {
        String site = "browser https://shop.example ", shop = "com.shop  ";
        saved("a sign-in", site + "ada/secret-1", page().web("text", "username", "", "ada").web("password", "password", "", "secret-1"));
        saved("a sign-in in an app", shop + "ada/secret-1", app().app(TEXT, "username", "ada").app(PASSWORD, "password", "secret-1"));
        saved("a new account", site + "ada@example.com/fresh-1",
                page().web("text", "first_name", "given-name", "Ada").web("email", "email", "", "ada@example.com").web("password", "new", "new-password", "fresh-1").web("password", "confirm", "new-password", "fresh-1"));
        saved("a new account under a new name", site + "ada/fresh-1", page().web("email", "email", "", "ada@example.com").web("text", "nick", "new-username", "ada").web("password", "p", "new-password", "fresh-1"));
        saved("a new account without hints", site + "ada@example.com/fresh-1", page().web("email", "email", "", "ada@example.com").web("password", "password", "", "fresh-1").web("password", "password_confirm", "", "fresh-1"));
        saved("a changed password", site + "/fresh-1", page().web("password", "old_password", "", "secret-1").web("password", "new_password", "", "fresh-1").web("password", "confirm_password", "", "fresh-1"));
        saved("a changed password without words", site + "/fresh-1", page().web("password", "a", "", "secret-1").web("password", "b", "", "fresh-1").web("password", "c", "", "fresh-1"));
        saved("the old password last", site + "/fresh-1", page().web("password", "x", "new-password", "fresh-1").web("password", "y", "new-password", "fresh-1").web("password", "z", "current-password", "secret-1"));
        saved("two forms, one filled", site + "ada/secret-1", page().web("text", "username", "", "ada").web("password", "password", "", "secret-1").web("email", "email", "", "").web("password", "new", "new-password", ""));
        saved("two forms, the other filled", site + "ada@example.com/fresh-1", page().web("text", "username", "", "").web("password", "password", "", "").web("email", "email", "", "ada@example.com").web("password", "new", "new-password", "fresh-1"));

        Form name = app().app(TEXT, "username", "ada"), password = app().app(PASSWORD, "password", "secret-1");
        saved("the name first", shop + "ada/secret-1", name, password);
        saved("the name first, a code last", shop + "ada/secret-1", name, password, app().app(TEXT, "otp", "123456"));
        saved("a hidden code nobody named after the sign-in", shop + "ada/secret-1", app().app(TEXT, "username", "ada").app(PASSWORD, "password", "secret-1"), app().app(PASSWORD, "field", "123456"));
        saved("the name first, a hidden code nobody named last", shop + "ada/secret-1", name, password, app().app(PASSWORD, "field", "123456"));
        saved("the name first, then digits as the password", shop + "ada/123456", name, app().app(PASSWORD, "password", "123456"));
        saved("a hidden card number after the sign-in", shop + "ada/secret-1", app().app(TEXT, "username", "ada").app(PASSWORD, "password", "secret-1"), app().app(PASSWORD, "field", "4111 1111 1111 1111"));
        saved("the name first on a site", site + "ada/secret-1", page().web("text", "username", "", "ada"), page().web("password", "password", "", "secret-1"));
        saved("the name of another app", shop + "/secret-1", new Form("com.other", "").app(TEXT, "username", "eve"), password);
        saved("the name of another site", site + "/secret-1", new Form("browser", "https://other.example").web("text", "username", "", "eve"), page().web("password", "password", "", "secret-1"));
        saved("only a name", "nothing", name);

        saved("a one-time code", "nothing", app().app(TEXT, "username", "ada").app(TEXT, "otp", "123456"));
        saved("a hidden one-time code", "nothing", app().app(PASSWORD, "otp_code", "123456"));
        saved("a hidden code nobody named", "nothing", app().app(PASSWORD, "field", "123456"));
        saved("a PIN alone", "nothing", app().app(PIN, "pin", "4711"));
        saved("a PIN with a name", shop + "ada/4711", app().app(TEXT, "username", "ada").app(PIN, "pin", "4711"));
        saved("a card", "nothing", page().web("text", "holder", "cc-name", "Ada").web("text", "number", "cc-number", "4111 1111 1111 1111").web("password", "cvv", "", "123"));
        saved("a hidden card number", "nothing", page().web("text", "username", "", "ada").web("password", "password", "", "4111 1111 1111 1111"));
        saved("nothing typed", "nothing", page().web("text", "username", "", "ada").web("password", "password", "", ""));
        saved("a password too long to keep whole", "nothing", app().app(TEXT, "username", "ada").app(PASSWORD, "password", "x".repeat(AutofillSaves.MAX + 1)));
        saved("spaces belong to a password", shop + "ada/ a b ", app().app(TEXT, "username", " ada ").app(PASSWORD, "password", " a b "));

        same(app().app(TEXT, "username", "").app(PASSWORD, "password", "").targets.keepable(), List.of(1), "the field Android watches");
        same(app().app(TEXT, "username", "").targets.nameOnly(), 0, "a screen with the name alone");
        same(page().web("password", "o", "current-password", "").web("password", "n", "new-password", "").targets.keepable(), List.of(1), "the old password is not watched");
        same(page().web("password", "cvv", "", "").targets.keepable(), List.of(), "the number on a card is not watched");
        same(app().app(PIN, "pin", "").targets.keepable(), List.of(), "nor a PIN alone");
        if (failures > 0) System.exit(1);
    }

    private static void same(Object got, Object want, String what) {
        if (want.equals(got)) return;
        failures++;
        System.err.println(what + ": got " + got + ", want " + want);
    }
}
