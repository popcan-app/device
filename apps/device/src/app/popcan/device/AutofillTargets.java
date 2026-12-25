package app.popcan.device;

import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

final class AutofillTargets<T> {
    private static final int CLASS = 0x0f, VARIATION = 0xff0;
    private static final int TEXT = 1, NUMBER = 2;
    private static final int TEXT_PLAIN = 0, TEXT_EMAIL = 0x20, TEXT_WEB_PLAIN = 0xa0, TEXT_WEB_EMAIL = 0xd0;
    private static final int TEXT_PASSWORD = 0x80, TEXT_VISIBLE_PASSWORD = 0x90, TEXT_WEB_PASSWORD = 0xe0, NUMBER_PASSWORD = 0x10;

    private static final String[] CODE = {"otp", "one-time-code"};
    private static final Set<String> SAYS_NOTHING = Set.of("on", "off", "true", "false", "none", "nope", "webauthn");

    final List<T> passwords = new ArrayList<>();
    private final List<T> named = new ArrayList<>();
    private final List<T> unnamed = new ArrayList<>();
    private final List<T> codes = new ArrayList<>();
    private T beforePassword, focusedUnnamed, focusedOther;

    void add(T id, String[] hints, int inputType, boolean hasFocus) {
        int variation = inputType & VARIATION;
        boolean text = (inputType & CLASS) == TEXT;
        if (hinted(hints, CODE)) {
            codes.add(id);
        } else if (hinted(hints, "password")) {
            password(id);
        } else if (hinted(hints, "username", "email")) {
            named.add(id);
        } else if (hasPurpose(hints)) {
            return;
        } else if (isPassword(inputType)) {
            password(id);
        } else if (text && (variation == TEXT_EMAIL || variation == TEXT_WEB_EMAIL)) {
            named.add(id);
        } else if (text && (variation == TEXT_PLAIN || variation == TEXT_WEB_PLAIN)) {
            unnamed.add(id);
            if (hasFocus) focusedUnnamed = id;
        } else if (!text && hasFocus) {
            focusedOther = id;
        }
    }

    private void password(T id) {
        if (passwords.isEmpty() && !unnamed.isEmpty()) beforePassword = unnamed.get(unnamed.size() - 1);
        passwords.add(id);
    }

    List<T> usernames() {
        if (!named.isEmpty()) return named;
        if (beforePassword != null) return List.of(beforePassword);
        if (passwords.isEmpty() && focusedUnnamed != null) return List.of(focusedUnnamed);
        return unnamed.size() == 1 ? unnamed : List.of();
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
        return focusedOther == null ? List.of() : List.of(focusedOther);
    }

    static String part(String code, int field, int fields) {
        return fields > 1 && fields == code.length() ? code.substring(field, field + 1) : code;
    }

    List<T> all() {
        Set<T> all = new LinkedHashSet<>(usernames());
        all.addAll(passwords);
        all.addAll(codes());
        return new ArrayList<>(all);
    }
}
