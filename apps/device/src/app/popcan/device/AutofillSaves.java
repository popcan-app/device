package app.popcan.device;

import java.util.List;
import java.util.Map;

/** Finds the login a person typed on one screen or on several after each other. */
final class AutofillSaves {
    static final int MAX = 2048;
    private static final int MAX_NAME = 300, CODE_DIGITS = 8, CARD_MIN = 12, CARD_MAX = 19;

    static final class Screen<T> {
        final String packageName;
        final AutofillTargets<T> targets;
        final Map<T, String> values;

        Screen(String packageName, AutofillTargets<T> targets, Map<T, String> values) {
            this.packageName = packageName;
            this.targets = targets;
            this.values = values;
        }

        private String value(T id) {
            String v = id == null ? null : values.get(id);
            return v == null ? "" : v;
        }

        private boolean filled(T id) {
            return !value(id).isEmpty();
        }
    }

    static final class Login {
        final String packageName, site, username, password;

        Login(String packageName, String site, String username, String password) {
            this.packageName = packageName;
            this.site = site;
            this.username = username;
            this.password = password;
        }
    }

    private AutofillSaves() {}

    /** Screens come oldest first. A name of an earlier screen counts only from the same app and site, a short number only without a better password. */
    static <T> Login login(List<Screen<T>> screens) {
        Login digits = null;
        for (int i = screens.size() - 1; i >= 0; i--) {
            Screen<T> s = screens.get(i);
            AutofillTargets.Kept<T> kept = s.targets.kept(s::filled);
            if (kept == null) continue;
            String own = s.value(kept.username).trim(), name = own, site = s.targets.site();
            for (int j = i - 1; j >= 0 && name.isEmpty(); j--) {
                Screen<T> before = screens.get(j);
                if (before.packageName.equals(s.packageName) && before.targets.site().equals(site)) name = before.value(before.targets.nameOnly()).trim();
            }
            String password = s.value(kept.password);
            if (!worth(name, password)) continue;
            Login l = new Login(s.packageName, site, name, password);
            if (worth(own, password)) return digits != null && !(l.packageName.equals(digits.packageName) && l.site.equals(digits.site)) ? digits : l;
            if (digits == null) digits = l;
        }
        return digits;
    }

    static boolean worth(String name, String password) {
        if (password == null || password.isEmpty() || password.length() > MAX || password.indexOf('\0') >= 0) return false;
        if (name.length() > MAX_NAME || name.indexOf('\0') >= 0) return false;
        return !card(password) && (!name.isEmpty() || password.length() > CODE_DIGITS || !password.chars().allMatch(Character::isDigit));
    }

    private static boolean card(String s) {
        String d = s.replaceAll("[ -]", "");
        if (d.length() < CARD_MIN || d.length() > CARD_MAX || !d.chars().allMatch(c -> c >= '0' && c <= '9')) return false;
        int sum = 0;
        for (int i = 0; i < d.length(); i++) {
            int n = d.charAt(d.length() - 1 - i) - '0';
            if (i % 2 == 1) n = n > 4 ? n * 2 - 9 : n * 2;
            sum += n;
        }
        return sum % 10 == 0;
    }
}
