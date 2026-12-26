package app.popcan.device;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

final class AutofillWords {
    enum Says { NOTHING, USER, MAIL, MAIL_AGAIN, MAYBE_USER, PHONE, CODE, MAYBE_CODE, PERSON, OTHER, NEVER }

    enum Pass { ANY, OLD, FRESH, AGAIN, PIN, CODE, OTHER }

    private static final int MAX = 200;

    private static final Set<String> NEVER = Set.of("search", "searchbox", "searchterm", "query", "q", "filter", "keyword", "keywords", "suche", "buscar", "recherche",
            "newsletter", "subscribe", "subscription", "captcha", "recaptcha", "honeypot");
    private static final Set<String> CODES = Set.of("otp", "totp", "mfa", "tfa", "otpcode", "otc");
    private static final String[] CODES_IN = {"onetime", "2fa", "twofactor", "twostep", "verificationcode", "verifycode", "authcode", "authenticationcode", "authenticatorcode",
            "smscode", "confirmationcode", "logincode", "signincode", "sixdigit", "6digit"};
    private static final Set<String> CODE_OF_ELSE = Set.of("postal", "postcode", "postalcode", "zip", "zipcode", "pincode", "promo", "promocode", "coupon", "voucher", "referral", "invite",
            "invitation", "discount", "gift", "cvv", "cvc", "csc", "country", "area", "dial", "sort", "backup", "recovery", "card");
    private static final Set<String> MAILS = Set.of("email", "mail", "emailaddress", "mailaddress", "useremail", "loginemail", "correo", "courriel");
    private static final Set<String> USERS = Set.of("identifier", "identifiant", "identification", "usuario", "utente", "utilisateur", "benutzer", "benutzername", "nutzername", "kennung",
            "uname", "uid", "usr", "usrname", "loginfmt");
    private static final String[] USERS_IN = {"username", "userid", "userlogin", "loginid", "loginname", "logonid", "logonname", "signinname", "accountname", "accountid", "accountnumber",
            "memberid", "membername", "membernumber", "membershipnumber", "customerid", "customernumber", "clientid", "clientnumber", "employeeid", "studentid"};
    private static final Set<String> MAYBE_USERS = Set.of("user", "login", "logon", "signin", "account", "member");
    private static final Set<String> PHONES = Set.of("phone", "tel", "telephone", "mobile", "cell", "cellphone", "msisdn", "phonenumber", "mobilenumber", "telefon", "telefono");
    private static final String[] PEOPLE_IN = {"firstname", "lastname", "surname", "fullname", "givenname", "familyname", "middlename", "birthday", "birthdate", "dateofbirth"};
    private static final Set<String> PEOPLE = Set.of("fname", "lname", "dob", "forename");
    private static final Set<String> OTHERS = Set.of("address", "address1", "address2", "street", "city", "town", "state", "province", "region", "company", "organization", "organisation",
            "tenant", "workspace", "domain", "subdomain", "host", "hostname", "server", "url", "website", "comment", "comments", "message", "subject", "note", "notes", "amount", "price",
            "quantity", "qty", "iban", "vat", "tax", "age", "gender", "title", "nickname", "displayname", "file", "date", "team");
    private static final Set<String> SAY_CODE = Set.of("code", "pin", "passcode", "token", "digit", "digits");
    private static final Set<String> SAY_AGAIN = Set.of("confirm", "confirmation", "confirmed", "repeat", "repeated", "retype", "reenter", "again", "verify", "repassword", "repass");
    private static final Set<String> SAY_FRESH = Set.of("new", "create", "choose", "signup", "register", "registration", "reset");
    private static final String[] FRESH_IN = {"newpass", "createpass", "createapass", "createyourpass", "choosepass", "chooseapass", "chooseyourpass", "setpass", "setapass"};

    private final List<String> words;
    private final String joined;

    private AutofillWords(String s) {
        String t = s == null ? "" : s.length() > MAX ? s.substring(0, MAX) : s;
        List<String> out = new ArrayList<>();
        for (String w : t.replaceAll("(?<=[a-z0-9])(?=[A-Z])|(?<=[A-Z])(?=[A-Z][a-z])", " ").split("[^\\p{L}\\p{N}]+")) {
            if (!w.isEmpty()) out.add(w.toLowerCase(Locale.ROOT));
        }
        words = out;
        joined = String.join("", out);
    }

    private boolean has(Set<String> wanted) {
        return !Collections.disjoint(words, wanted);
    }

    private boolean in(String... wanted) {
        return Arrays.stream(wanted).anyMatch(joined::contains);
    }

    private static String last(String name) {
        String s = name == null ? "" : name;
        String found = s;
        for (String part : s.split("[\\[\\].:]")) if (part.chars().anyMatch(Character::isLetter)) found = part;
        return found;
    }

    private static Says one(String s) {
        if (s == null || s.isBlank()) return Says.NOTHING;
        if (s.indexOf('@') > 0) return Says.MAIL;
        AutofillWords w = new AutofillWords(s);
        if (w.has(NEVER)) return Says.NEVER;
        boolean code = w.has(SAY_CODE), mail = w.has(MAILS), choice = w.words.contains("or");
        if (w.has(CODE_OF_ELSE) && !mail && !w.in(USERS_IN)) return Says.OTHER;
        if (w.has(CODES) || w.in(CODES_IN) || code && !choice && (mail || w.words.contains("sms"))) return Says.CODE;
        if (w.has(PEOPLE) || w.in(PEOPLE_IN)) return Says.PERSON;
        if (mail && !choice && w.has(Set.of("confirm", "confirmation", "repeat", "retype", "reenter", "again"))) return Says.MAIL_AGAIN;
        if (w.has(USERS) || w.in(USERS_IN)) return Says.USER;
        if (mail) return Says.MAIL;
        if (w.has(OTHERS)) return Says.OTHER;
        if (w.has(PHONES)) return Says.PHONE;
        if (code) return Says.MAYBE_CODE;
        return w.has(MAYBE_USERS) ? Says.MAYBE_USER : Says.NOTHING;
    }

    static Says field(String name, String id, String label, String placeholder) {
        Says best = Says.NOTHING;
        for (String s : new String[] {last(name), id, label, placeholder}) {
            Says says = one(s);
            if (says == Says.NEVER) return says;
            if (best == Says.NOTHING || firmer(says, best)) best = says;
        }
        return best;
    }

    private static boolean firmer(Says says, Says than) {
        switch (than) {
            case MAYBE_USER:
                return says != Says.NOTHING && says != Says.MAYBE_USER;
            case MAYBE_CODE:
                return says == Says.CODE || says == Says.OTHER;
            case PHONE:
                return says == Says.USER || says == Says.MAIL || says == Says.CODE;
            case MAIL:
                return says == Says.MAIL_AGAIN;
            default:
                return false;
        }
    }

    static Pass password(String name, String id, String label, String placeholder) {
        AutofillWords key = new AutofillWords(last(name) + " " + (id == null ? "" : id));
        AutofillWords said = new AutofillWords((label == null ? "" : label) + " " + (placeholder == null ? "" : placeholder));
        Set<String> all = new HashSet<>(key.words);
        all.addAll(said.words);
        if (!Collections.disjoint(all, Set.of("old", "current", "existing"))) return Pass.OLD;
        if (!Collections.disjoint(all, Set.of("cvv", "cvc", "csc")) || key.in("securitycode") || said.in("securitycode")) return Pass.OTHER;
        if (key.has(CODES) || key.in(CODES_IN) || said.has(CODES) || said.in(CODES_IN)) return Pass.CODE;
        if (!Collections.disjoint(all, SAY_AGAIN) || key.words.stream().anyMatch(w -> w.matches("(pass|password|passwd|pwd|pw)?2"))) return Pass.AGAIN;
        if (key.has(SAY_FRESH) || key.in(FRESH_IN) || said.in(FRESH_IN)) return Pass.FRESH;
        return all.contains("pin") && Collections.disjoint(all, Set.of("password", "pass", "passwd", "pwd")) ? Pass.PIN : Pass.ANY;
    }

    static boolean signUp(String form) {
        AutofillWords w = new AutofillWords(form);
        return (w.has(Set.of("register", "registration")) || w.in("signup", "createaccount", "newaccount", "newuser")) && !w.in("login", "signin", "logon");
    }

    static boolean never(String form) {
        return new AutofillWords(form).has(NEVER);
    }
}
