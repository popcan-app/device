package app.popcan.device;

import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

final class AutofillTargets<T> {
    private static final int CLASS = 0x0f, VARIATION = 0xff0;
    private static final int TEXT = 1, NUMBER = 2;
    private static final int TEXT_PASSWORD = 0x80, TEXT_VISIBLE_PASSWORD = 0x90, TEXT_WEB_PASSWORD = 0xe0, NUMBER_PASSWORD = 0x10;

    private static final String[] CODE = {"otp", "one-time-code"};

    final List<T> usernames = new ArrayList<>();
    final List<T> passwords = new ArrayList<>();
    private final List<T> codes = new ArrayList<>();
    private T focused;

    void add(T id, String[] hints, int inputType, boolean hasFocus) {
        if (hasFocus) focused = id;
        if (hinted(hints, CODE)) {
            codes.add(id);
        } else if (hinted(hints, "password") || isPassword(inputType)) {
            passwords.add(id);
        } else if (hinted(hints, "username", "email") || (inputType & CLASS) == TEXT) {
            usernames.add(id);
        }
    }

    private static boolean hinted(String[] hints, String... wanted) {
        if (hints == null) return false;
        for (String h : hints) {
            if (h == null) continue;
            for (String w : wanted) if (h.toLowerCase(Locale.ROOT).contains(w)) return true;
        }
        return false;
    }

    static String hint(String[] hints) {
        String first = "";
        if (hints == null) return first;
        for (String h : hints) {
            if (h == null) continue;
            if (hinted(new String[] {h}, CODE)) return h;
            if (first.isEmpty()) first = h;
        }
        return first;
    }

    private static boolean isPassword(int inputType) {
        int v = inputType & VARIATION;
        switch (inputType & CLASS) {
            case TEXT:
                return v == TEXT_PASSWORD || v == TEXT_VISIBLE_PASSWORD || v == TEXT_WEB_PASSWORD;
            case NUMBER:
                return v == NUMBER_PASSWORD;
            default:
                return false;
        }
    }

    List<T> codes() {
        if (!codes.isEmpty()) return codes;
        if (focused == null || usernames.contains(focused) || passwords.contains(focused)) return List.of();
        return List.of(focused);
    }

    static String part(String code, int field, int fields) {
        return fields > 1 && fields == code.length() ? code.substring(field, field + 1) : code;
    }

    List<T> all() {
        Set<T> all = new LinkedHashSet<>(usernames);
        all.addAll(passwords);
        all.addAll(codes);
        if (focused != null) all.add(focused);
        return new ArrayList<>(all);
    }
}
