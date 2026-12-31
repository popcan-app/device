package app.popcan.device;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.function.Predicate;

final class AutofillTargets<T> {
    private static final int CLASS = 0x0f, VARIATION = 0xff0, MULTI_LINE = 0x20000;
    private static final int TEXT = 1, NUMBER = 2, PHONE = 3;
    private static final int TEXT_PLAIN = 0, TEXT_EMAIL = 0x20, TEXT_PERSON = 0x60, TEXT_WEB_PLAIN = 0xa0, TEXT_WEB_EMAIL = 0xd0;
    private static final int TEXT_PASSWORD = 0x80, TEXT_VISIBLE_PASSWORD = 0x90, TEXT_WEB_PASSWORD = 0xe0, NUMBER_PASSWORD = 0x10;
    private static final int BOXES = 4;

    static final String USERNAME = "username", PASSWORD = "password", ONE_TIME = "one-time-code";
    private static final String[] CODE = {"otp", ONE_TIME};
    private static final Set<String> SAYS_NOTHING = Set.of("on", "off", "true", "false", "none", "nope", "webauthn");

    static final class Shape {
        String[] hints;
        String site = "", tag = "", type = "", name = "", id = "", label = "", placeholder = "";
        int inputType, maxLength;
        boolean focused;
    }

    private enum Kind { USER, PLAIN, VAGUE, PHONE, NUMBER, CODE, MAYBE_CODE, PASSWORD, SEEN, PERSON, OTHER }

    private static final int HINTED = 4, NAMED = 3, MAIL = 2, MAYBE = 1;

    private static final class Item<T> {
        final T id;
        final String site;
        final boolean focused;
        final int maxLength;
        boolean signUp, newName;
        Kind kind = Kind.OTHER;
        int rank;
        AutofillWords.Pass pass = AutofillWords.Pass.ANY;

        Item(T id, Shape s) {
            this.id = id;
            site = s.site;
            focused = s.focused;
            maxLength = s.maxLength;
        }

        Item<T> as(Kind k) {
            kind = k;
            return this;
        }

        Item<T> user(int r) {
            rank = r;
            return as(Kind.USER);
        }

        Item<T> password(AutofillWords.Pass p) {
            pass = p;
            if (p == AutofillWords.Pass.CODE) return as(Kind.CODE);
            return as(p == AutofillWords.Pass.OTHER ? Kind.OTHER : Kind.PASSWORD);
        }
    }

    private static final class Form {
        final String site;
        final boolean signUp, elsewhere;

        Form(String site, String name, String id) {
            this.site = site;
            signUp = AutofillWords.signUp(name) || AutofillWords.signUp(id);
            elsewhere = AutofillWords.never(name) || AutofillWords.never(id);
        }
    }

    private final List<Item<T>> seen = new ArrayList<>(), items = new ArrayList<>();
    private final List<Form> forms = new ArrayList<>();
    private boolean signUp, elsewhere, settled;
    private List<T> usernames = List.of(), passwords = List.of(), codes = List.of();

    void form(String site, String name, String id) {
        forms.add(new Form(site, name, id));
        settled = false;
    }

    String site() {
        for (Item<T> i : seen) if (i.focused) return i.site;
        return seen.isEmpty() ? "" : seen.get(0).site;
    }

    void add(T id, Shape s) {
        Item<T> i = new Item<>(id, s);
        seen.add(i);
        settled = false;
        if (hinted(s.hints, CODE)) {
            i.as(Kind.CODE);
        } else if (hinted(s.hints, "new-password", "newpassword")) {
            i.password(AutofillWords.Pass.FRESH);
        } else if (hinted(s.hints, "current-password")) {
            i.password(AutofillWords.Pass.OLD);
        } else if (hinted(s.hints, PASSWORD)) {
            AutofillWords.Pass p = words(s);
            i.password(p == AutofillWords.Pass.CODE || p == AutofillWords.Pass.OTHER ? AutofillWords.Pass.ANY : p);
        } else if (hinted(s.hints, "newusername", "new-username")) {
            i.signUp = i.newName = true;
        } else if (hinted(s.hints, USERNAME)) {
            i.user(HINTED);
        } else if (hinted(s.hints, "email")) {
            mail(i, s);
        } else if (hasPurpose(s.hints)) {
            if (hinted(s.hints, "given-name", "givenname", "family-name", "familyname", "bday", "birthdate")) i.as(Kind.PERSON);
        } else if (!s.tag.isEmpty()) {
            web(i, s);
        } else {
            app(i, s);
        }
    }

    private void web(Item<T> i, Shape s) {
        if (!s.tag.equalsIgnoreCase("input")) return;
        switch (s.type.trim().toLowerCase(Locale.ROOT)) {
            case "password":
                i.password(words(s));
                return;
            case "email":
                mail(i, s);
                return;
            case "":
            case "text":
                said(i, s, Kind.PLAIN);
                return;
            case "tel":
                said(i, s, Kind.PHONE);
                return;
            case "number":
                said(i, s, Kind.NUMBER);
                return;
            default:
        }
    }

    private void app(Item<T> i, Shape s) {
        int variation = s.inputType & VARIATION;
        switch (s.inputType & CLASS) {
            case 0:
                said(i, s, Kind.VAGUE);
                return;
            case NUMBER:
                if (variation == NUMBER_PASSWORD) i.password(words(s));
                else said(i, s, Kind.NUMBER);
                return;
            case PHONE:
                said(i, s, Kind.PHONE);
                return;
            case TEXT:
                break;
            default:
                return;
        }
        switch (variation) {
            case TEXT_PASSWORD:
            case TEXT_WEB_PASSWORD:
                i.password(words(s));
                return;
            case TEXT_VISIBLE_PASSWORD:
                said(i, s, Kind.SEEN);
                i.pass = words(s);
                return;
            case TEXT_EMAIL:
            case TEXT_WEB_EMAIL:
                mail(i, s);
                return;
            case TEXT_PLAIN:
            case TEXT_WEB_PLAIN:
                said(i, s, (s.inputType & MULTI_LINE) == 0 ? Kind.PLAIN : Kind.OTHER);
                return;
            case TEXT_PERSON:
                said(i, s, Kind.OTHER);
                if (i.kind != Kind.USER && i.kind != Kind.PERSON) i.as(Kind.OTHER);
                return;
            default:
        }
    }

    private static AutofillWords.Pass words(Shape s) {
        return AutofillWords.password(s.name, s.id, s.label, s.placeholder);
    }

    private void mail(Item<T> i, Shape s) {
        said(i, s, Kind.USER);
        if (i.kind == Kind.USER) i.rank = Math.max(i.rank, MAIL);
        else if (i.kind == Kind.MAYBE_CODE || i.kind == Kind.PHONE) i.user(MAIL);
    }

    private void said(Item<T> i, Shape s, Kind otherwise) {
        switch (AutofillWords.field(s.name, s.id, s.label, s.placeholder)) {
            case USER:
                i.user(NAMED);
                return;
            case MAIL:
                i.user(MAIL);
                return;
            case MAIL_AGAIN:
                i.signUp = true;
                i.as(Kind.OTHER);
                return;
            case MAYBE_USER:
                i.user(MAYBE);
                return;
            case PHONE:
                i.as(Kind.PHONE);
                return;
            case CODE:
                i.as(Kind.CODE);
                return;
            case MAYBE_CODE:
                i.as(Kind.MAYBE_CODE);
                return;
            case PERSON:
                i.as(Kind.PERSON);
                return;
            case OTHER:
            case NEVER:
                i.as(Kind.OTHER);
                return;
            default:
                i.as(otherwise);
        }
    }

    private void settle() {
        if (settled) return;
        settled = true;
        usernames = passwords = codes = List.of();
        String site = site();
        items.clear();
        for (Item<T> i : seen) if (i.site.equals(site)) items.add(i);
        signUp = items.stream().anyMatch(i -> i.signUp) || forms.stream().anyMatch(f -> f.signUp && f.site.equals(site));
        elsewhere = forms.stream().anyMatch(f -> f.elsewhere && f.site.equals(site));
        boolean real = any(Kind.PASSWORD);
        for (Item<T> i : items) if (i.kind == Kind.SEEN) i.as(real ? Kind.PLAIN : Kind.PASSWORD);
        if (items.stream().filter(this::box).count() >= BOXES) for (Item<T> i : items) if (box(i)) i.as(Kind.CODE);
        List<Item<T>> all = of(Kind.PASSWORD);
        Item<T> current = current(all);
        int until = current == null ? items.size() : items.indexOf(current);
        boolean asked = current != null && current.pass == AutofillWords.Pass.OLD;
        boolean fresh = !asked && (signUp || current == null && !all.isEmpty() || of(Kind.PERSON).size() > 1 || current != null && nameAndMail(until));
        Item<T> user = fresh ? null : current != null ? beside(items, until) : elsewhere ? null : alone();
        if (user != null) usernames = List.of(user.id);
        if (!fresh && current != null) passwords = List.of(current.id);
        List<T> found = new ArrayList<>();
        for (Item<T> i : items) if (i != user && (i.kind == Kind.CODE || i.kind == Kind.MAYBE_CODE)) found.add(i.id);
        if (found.isEmpty() && user == null && all.isEmpty() && !fresh && !elsewhere) {
            for (Item<T> i : items) if (i.kind == Kind.NUMBER && i.focused) found.add(i.id);
        }
        codes = found;
    }

    private boolean box(Item<T> i) {
        return i.maxLength == 1 && i.kind != Kind.OTHER && i.kind != Kind.PERSON;
    }

    private boolean any(Kind k) {
        return items.stream().anyMatch(i -> i.kind == k);
    }

    private List<Item<T>> of(Kind k) {
        List<Item<T>> out = new ArrayList<>();
        for (Item<T> i : items) if (i.kind == k) out.add(i);
        return out;
    }

    private Item<T> current(List<Item<T>> all) {
        List<Item<T>> plain = new ArrayList<>(), again = new ArrayList<>(), pins = new ArrayList<>();
        Item<T> fresh = null;
        for (Item<T> i : all) {
            switch (i.pass) {
                case OLD:
                    return i;
                case FRESH:
                    if (fresh == null) fresh = i;
                    break;
                case AGAIN:
                    again.add(i);
                    break;
                case PIN:
                    pins.add(i);
                    break;
                default:
                    plain.add(i);
            }
        }
        if (plain.isEmpty()) plain = pins;
        if (fresh != null) return !plain.isEmpty() && all.indexOf(plain.get(0)) < all.indexOf(fresh) ? plain.get(0) : null;
        if (plain.isEmpty()) return again.size() == 1 ? again.get(0) : null;
        if (plain.size() == 1) return again.isEmpty() ? plain.get(0) : null;
        return plain.size() + again.size() > 2 ? plain.get(0) : null;
    }

    private boolean nameAndMail(int until) {
        boolean name = false, mail = false;
        for (Item<T> i : items.subList(0, until)) {
            name |= i.kind == Kind.USER && i.rank >= NAMED;
            mail |= i.kind == Kind.USER && i.rank == MAIL;
        }
        return name && mail;
    }

    private Item<T> beside(List<Item<T>> of, int until) {
        List<Item<T>> before = of.subList(0, until);
        Item<T> anywhere = best(of), near = best(before);
        if (anywhere != null && anywhere.rank == HINTED) return anywhere;
        if (near != null) return near;
        for (Kind k : new Kind[] {Kind.PLAIN, Kind.VAGUE, Kind.PHONE, Kind.NUMBER, Kind.MAYBE_CODE}) {
            for (int i = until - 1; i >= 0; i--) if (of.get(i).kind == k) return of.get(i);
        }
        if (anywhere != null) return anywhere;
        List<Item<T>> plain = new ArrayList<>();
        for (Item<T> i : of) if (i.kind == Kind.PLAIN) plain.add(i);
        return plain.size() == 1 ? plain.get(0) : null;
    }

    private Item<T> alone() {
        Item<T> named = best(items);
        if (named != null || any(Kind.CODE) || any(Kind.MAYBE_CODE)) return named;
        for (Kind k : new Kind[] {Kind.PLAIN, Kind.VAGUE, Kind.PHONE}) for (Item<T> i : of(k)) if (i.focused) return i;
        List<Item<T>> plain = of(Kind.PLAIN);
        return plain.size() == 1 ? plain.get(0) : null;
    }

    private Item<T> best(List<Item<T>> of) {
        Item<T> best = null;
        for (Item<T> i : of) {
            if (i.kind == Kind.USER && (best == null || i.rank > best.rank || i.rank == best.rank && i.focused)) best = i;
        }
        return best;
    }

    private static boolean hasPurpose(String[] hints) {
        if (hints == null) return false;
        for (String h : hints) {
            if (h == null || h.isBlank()) continue;
            String word = h.trim().toLowerCase(Locale.ROOT);
            if (!SAYS_NOTHING.contains(word) && !word.startsWith("section-")) return true;
        }
        return false;
    }

    private static boolean hinted(String[] hints, String... wanted) {
        if (hints == null) return false;
        for (String h : hints) {
            if (h == null) continue;
            for (String w : wanted) if (h.toLowerCase(Locale.ROOT).contains(w)) return true;
        }
        return false;
    }

    String hint(T id) {
        if (usernames().contains(id)) return USERNAME;
        if (passwords().contains(id)) return PASSWORD;
        return codes().contains(id) ? ONE_TIME : "";
    }

    List<T> usernames() {
        settle();
        return usernames;
    }

    List<T> passwords() {
        settle();
        return passwords;
    }

    List<T> codes() {
        settle();
        return codes;
    }

    List<T> all() {
        Set<T> all = new LinkedHashSet<>(usernames());
        all.addAll(passwords());
        all.addAll(codes());
        return new ArrayList<>(all);
    }

    static final class Kept<T> {
        final T username, password;

        Kept(T username, T password) {
            this.username = username;
            this.password = password;
        }
    }

    /** The fields a password worth keeping is typed into; more than one when the page has several forms. */
    List<T> keepable() {
        settle();
        List<T> out = new ArrayList<>();
        for (Item<T> i : of(Kind.PASSWORD)) {
            if (i.pass == AutofillWords.Pass.OLD && of(Kind.PASSWORD).size() > 1 || i.pass == AutofillWords.Pass.AGAIN) continue;
            if (i.pass == AutofillWords.Pass.PIN && name(i, x -> true) == null) continue;
            out.add(i.id);
        }
        return out;
    }

    /** Which of the filled fields hold the password that is valid from now on and the name that goes with it. */
    Kept<T> kept(Predicate<T> filled) {
        settle();
        List<Item<T>> all = new ArrayList<>();
        for (Item<T> i : of(Kind.PASSWORD)) if (filled.test(i.id)) all.add(i);
        Item<T> password = lasting(all);
        if (password == null) return null;
        Item<T> name = name(password, filled);
        if (name == null && password.pass == AutofillWords.Pass.PIN) return null;
        return new Kept<>(name == null ? null : name.id, password.id);
    }

    private Item<T> lasting(List<Item<T>> all) {
        Item<T> current = current(all);
        for (Item<T> i : all) if (i.pass == AutofillWords.Pass.FRESH) return i;
        for (Item<T> i : all) if (i != current && i.pass == AutofillWords.Pass.ANY) return i;
        return current != null || all.isEmpty() ? current : all.get(0);
    }

    private Item<T> name(Item<T> password, Predicate<T> filled) {
        for (Item<T> i : items) if (i.newName && filled.test(i.id)) return i;
        List<Item<T>> typed = new ArrayList<>(items);
        typed.removeIf(i -> i != password && !filled.test(i.id));
        return beside(typed, typed.indexOf(password));
    }

    /** The field with the name on a screen that asks for the password later. */
    T nameOnly() {
        settle();
        if (any(Kind.PASSWORD)) return null;
        for (Item<T> i : items) if (i.newName) return i.id;
        Item<T> named = best(items);
        return named != null ? named.id : usernames.isEmpty() ? null : usernames.get(0);
    }

    static String part(String code, int field, int fields) {
        return fields > 1 && fields == code.length() ? code.substring(field, field + 1) : code;
    }

    static <T> Map<T, String> values(List<T> users, List<T> passwords, List<T> codes, String username, String password, String otp) {
        Map<T, String> out = new LinkedHashMap<>();
        if (users != null && !username.isEmpty()) for (T id : users) out.put(id, username);
        if (passwords != null && !password.isEmpty()) for (T id : passwords) out.put(id, password);
        if (codes != null && !otp.isEmpty()) for (int i = 0; i < codes.size(); i++) out.put(codes.get(i), part(otp, i, codes.size()));
        return out;
    }
}
