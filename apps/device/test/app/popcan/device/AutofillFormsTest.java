package app.popcan.device;

import java.util.List;
import java.util.Map;

public final class AutofillFormsTest {
    private static final int TEXT = 1, NUMBER = 2, PHONE = 3, PASSWORD = 0x81, SHOWN = 0x91, EMAIL = 0x21, PERSON = 0x61, LINES = 0x20001;
    private static int failures;

    private static AutofillTargets.Shape web(String type, String name, String id, String label, String... autocomplete) {
        AutofillTargets.Shape s = new AutofillTargets.Shape();
        s.tag = "input";
        s.type = type;
        s.name = name;
        s.id = id;
        s.label = label;
        s.hints = autocomplete;
        return s;
    }

    private static AutofillTargets.Shape app(int inputType, String id, String hint) {
        AutofillTargets.Shape s = new AutofillTargets.Shape();
        s.inputType = inputType;
        s.id = id;
        s.placeholder = hint;
        return s;
    }

    private static AutofillTargets.Shape focused(AutofillTargets.Shape s) {
        s.focused = true;
        return s;
    }

    private static AutofillTargets.Shape box(AutofillTargets.Shape s) {
        s.maxLength = 1;
        return s;
    }

    private static void form(String what, List<Integer> users, List<Integer> passwords, List<Integer> codes, AutofillTargets.Shape... fields) {
        named(what, "", users, passwords, codes, fields);
    }

    private static void named(String what, String form, List<Integer> users, List<Integer> passwords, List<Integer> codes, AutofillTargets.Shape... fields) {
        AutofillTargets<Integer> t = new AutofillTargets<>();
        t.form("", form, "");
        for (int i = 0; i < fields.length; i++) t.add(i, fields[i]);
        same(t.usernames(), users, what + ": user name");
        same(t.passwords(), passwords, what + ": password");
        same(t.codes(), codes, what + ": code");
    }

    private static void framed(String what, int touched, String site, List<Integer> users, List<Integer> passwords) {
        AutofillTargets<Integer> t = new AutofillTargets<>();
        for (int i = 0; i < 4; i++) {
            AutofillTargets.Shape s = web(i % 2 == 0 ? "text" : "password", "", "", "");
            s.site = i < 2 ? "https://shop.example" : "https://other.example";
            s.focused = i == touched;
            t.add(i, s);
        }
        t.form(users.contains(0) ? "https://other.example" : "https://shop.example", "signup", "");
        same(t.site(), site, what + ": site");
        same(t.usernames(), users, what + ": user name");
        same(t.passwords(), passwords, what + ": password");
    }

    public static void main(String[] args) {
        List<Integer> no = List.of(), first = List.of(0), second = List.of(1), third = List.of(2);

        form("a page that names nothing", first, second, no, focused(web("text", "", "", "")), web("password", "", "", ""));
        form("a page with autocomplete off", first, second, no, web("text", "f1", "f1", "", "off"), focused(web("password", "f2", "f2", "", "off")));
        form("a type left out", first, second, no, web("", "u", "", ""), web("password", "p", "", ""));
        form("hints with webauthn", first, second, no, web("text", "", "", "", "username", "webauthn"), web("password", "", "", "", "current-password", "webauthn"));
        form("a blog", first, second, no, web("text", "log", "user_login", "Username or Email Address"), web("password", "pwd", "user_pass", "Password"));
        form("names in brackets", first, second, no, web("email", "user[email]", "user_email", "Email"), web("password", "user[password]", "user_password", "Password"));
        form("a field called name", first, second, no, web("text", "name", "edit-name", "Username"), web("password", "pass", "edit-pass", "Password"));
        form("a phone as user name", first, second, no, web("tel", "phone", "phone", "Phone number"), web("password", "pass", "", "Password"));
        form("a customer number", first, second, no, web("number", "custno", "", "Number"), web("password", "pass", "", ""));
        form("a search above the login", second, third, no, web("text", "q", "", "Search"), focused(web("text", "", "", "")), web("password", "", "", ""));
        form("only a search beside the password", no, second, no, web("search", "s", "", ""), web("password", "", "", ""));
        form("a company before the user", second, third, no, web("text", "company", "", "Company"), web("text", "login", "", "Login"), web("password", "password", "", ""));
        form("a domain after the user", first, third, no, web("text", "username", "", ""), web("text", "domain", "", "Domain"), web("password", "password", "", ""));
        form("a newsletter below", first, second, no, web("text", "a", "", ""), web("password", "b", "", ""), web("email", "email", "", "Email"));
        form("a code under the password", first, second, third, web("text", "login", "", ""), web("password", "password", "", ""), web("text", "totp", "", "Two-factor code"));
        form("a captcha", first, second, no, web("text", "user", "", ""), web("password", "pass", "", ""), focused(web("text", "captcha_code", "", "Enter the code")));
        form("a placeholder address", first, second, no, web("text", "f", "", "name@company.example"), web("password", "p", "", ""));
        form("a bank", first, second, no, web("text", "", "", "Username or card number"), web("password", "", "", "PIN"));
        named("a form named login", "login-form", first, second, no, web("text", "a", "", ""), web("password", "b", "", ""));
        form("a password that is asked again", no, first, no, web("password", "sudo_password", "", "Confirm your password"));

        form("first step", first, no, no, focused(web("email", "identifier", "identifierId", "Email or phone")));
        form("first step without a name", first, no, no, focused(web("text", "", "", "")));
        form("first step beside a search", second, no, no, web("text", "q", "", "Search"), web("text", "username", "", ""));
        form("first step by phone", first, no, no, focused(web("tel", "", "", "Mobile number")));
        form("second step", no, first, no, focused(web("password", "Passwd", "", "Enter your password")));
        form("a step with only a search", no, no, no, focused(web("text", "q", "", "")));
        named("a form for searching", "site-search", no, no, no, focused(web("text", "", "", "")));
        named("a newsletter", "newsletter", no, no, no, focused(web("email", "email", "", "")));

        form("a code by its hint", no, no, first, focused(web("text", "", "", "", "one-time-code")));
        form("a code by its name", no, no, first, focused(web("tel", "otpCode", "", "")));
        form("a code by its label", no, no, first, focused(web("text", "c", "", "Verification code")));
        form("a code sent by mail", no, no, first, focused(web("text", "code", "", "Code sent to your email")));
        form("a bare code", no, no, first, focused(web("number", "code", "", "")));
        form("a promotion code", no, no, no, focused(web("text", "code", "", "Promo code")));
        form("a postal code", no, no, no, focused(web("text", "postal_code", "", "")));
        form("a backup code", no, no, no, focused(web("text", "backup_code", "", "Backup code")));
        form("a box for each digit", no, no, List.of(0, 1, 2, 3, 4, 5), focused(box(web("tel", "", "", ""))), box(web("tel", "", "", "")), box(web("tel", "", "", "")),
                box(web("tel", "", "", "")), box(web("tel", "", "", "")), box(web("tel", "", "", "")));

        form("sign-up by hint", no, no, no, web("email", "email", "", "", "username"), web("password", "password", "", "", "new-password"));
        form("sign-up with the password twice", no, no, no, web("text", "username", "", ""), web("password", "password", "", ""), web("password", "password2", "", ""));
        form("sign-up with two that say nothing", no, no, no, web("text", "a", "", ""), web("password", "b", "", ""), web("password", "c", "", ""));
        form("sign-up with a confirmation", no, no, no, web("email", "user[email]", "", ""), web("password", "user[password]", "", ""), web("password", "user[password_confirmation]", "", ""));
        form("sign-up by its label", no, no, no, web("email", "email", "", ""), web("password", "password", "", "Create a password"));
        form("sign-up by name and mail", no, no, no, web("text", "username", "", ""), web("email", "email", "", ""), web("password", "password", "", ""));
        form("sign-up by the person", no, no, no, web("text", "first_name", "", ""), web("text", "last_name", "", ""), web("email", "email", "", ""), web("password", "password", "", ""));
        named("sign-up by the form", "registerForm", no, no, no, web("email", "email", "", ""), web("password", "password", "", ""));
        form("a changed password", no, first, no, web("password", "old_password", "", ""), web("password", "new_password", "", ""), web("password", "confirm_password", "", ""));
        form("a changed password that says little", no, first, no, web("password", "a", "", ""), web("password", "b", "", ""), web("password", "c", "", ""));
        form("a reset password", no, no, no, web("password", "new_password", "", ""), web("password", "new_password_again", "", ""));

        form("an app without hints", first, second, no, focused(app(TEXT, "", "")), app(PASSWORD, "", ""));
        form("an app that names its fields", first, second, no, app(TEXT, "edit_username", "Username"), app(PASSWORD, "edit_password", "Password"));
        form("an app with a mail address", first, second, no, app(EMAIL, "", ""), app(PASSWORD, "", ""));
        form("an app that hides suggestions", first, second, no, app(SHOWN, "", ""), app(PASSWORD, "", ""));
        form("an app that shows the password", first, second, no, app(TEXT, "", ""), app(SHOWN, "", ""));
        form("an app with a number for the user", first, second, no, focused(app(NUMBER, "", "")), app(PASSWORD, "", ""));
        form("an app with a phone for the user", first, second, no, focused(app(PHONE, "", "")), app(PASSWORD, "", ""));
        form("an app with a name type", first, second, no, app(PERSON, "username", ""), app(PASSWORD, "", ""));
        form("an app that says no type", first, second, no, focused(app(0, "", "")), app(PASSWORD, "", ""));
        form("an app with a server", second, third, no, app(TEXT, "server_url", "Server"), app(TEXT, "", ""), app(PASSWORD, "", ""));
        form("a message", no, no, no, focused(app(LINES, "", "Write something")));
        form("a code in an app", no, no, first, focused(app(NUMBER, "", "")));
        form("a search in an app", no, no, no, focused(app(TEXT, "search_src_text", "Search")));

        framed("the page around a frame", 0, "https://shop.example", first, second);
        framed("a frame of another site", 2, "https://other.example", third, List.of(3));
        framed("no field touched", -1, "https://shop.example", first, second);

        AutofillTargets<Integer> t = new AutofillTargets<>();
        t.add(0, web("text", "", "", "", "off"));
        t.add(1, web("password", "", "", ""));
        same(t.hint(0, new String[] {"off"}), "username", "the server hears what a field was taken for");
        same(t.hint(1, null), "password", "also without any hint");
        same(t.hint(1, new String[] {"current-password"}), "current-password", "a hint stays as it is");

        same(AutofillTargets.values(first, second, no, "ada", "pw", ""), Map.of(0, "ada", 1, "pw"), "both fields get their value");
        same(AutofillTargets.values(first, second, no, "ada", "", "123456"), Map.of(0, "ada"), "a code goes to no other field");
        same(AutofillTargets.values(no, no, first, "ada", "pw", ""), Map.of(), "without a value there is nothing to fill");
        same(AutofillTargets.values(null, null, null, "ada", "pw", "1"), Map.of(), "nor without a field");
        if (failures > 0) System.exit(1);
    }

    private static void same(Object got, Object want, String what) {
        if (got.equals(want)) return;
        failures++;
        System.err.println(what + ": got " + got + ", want " + want);
    }
}
