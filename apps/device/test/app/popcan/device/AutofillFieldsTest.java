package app.popcan.device;

import app.popcan.device.AutofillFields.Field;
import java.util.ArrayList;
import java.util.List;

public final class AutofillFieldsTest {
    private static final String CERT = TrustedChromium.CERT_SHA256;
    private static final int COUNT = 50;
    private static final int HINT = 256;
    private static final int VALUE = 16 * 1024;

    public static void main(String[] args) {
        String before = AutofillIdentity.webDomain("org.chromium.chrome", List.of(CERT), "https://good.example");
        List<Field> hostile = new ArrayList<>();
        hostile.add(new Field("https://evil.example", "password", "https://evil.example"));
        hostile.add(new Field(repeat("h", 9999), repeat("t", 9999), repeat("v", 99999)));
        hostile.add(new Field("‮world", "\u0007", "😀"));
        List<Field> norm = AutofillFields.normalize(hostile, COUNT, HINT, VALUE);
        String after = AutofillIdentity.webDomain("org.chromium.chrome", List.of(CERT), "https://good.example");
        check(before.equals(after) && after.equals("https://good.example"),
                "hostile field text never changes the trusted identity");
        check(!norm.isEmpty(), "hostile fields still produce display descriptors");

        List<Field> many = new ArrayList<>();
        for (int i = 0; i < 200; i++) many.add(new Field("h" + i, "t", "v"));
        check(AutofillFields.normalize(many, COUNT, HINT, VALUE).size() == COUNT, "field count is capped");

        Field giant = AutofillFields.normalize(List.of(new Field(repeat("x", 9999), repeat("y", 9999), repeat("z", 99999))),
                COUNT, HINT, VALUE).get(0);
        check(giant.hint.length() == HINT && giant.type.length() == HINT && giant.value.length() == VALUE,
                "hint, type and value lengths are each capped");

        Field nul = AutofillFields.normalize(List.of(new Field("a\0b", "c\0", "d\0e")), COUNT, HINT, VALUE).get(0);
        check(nul.hint.indexOf('\0') < 0 && nul.type.indexOf('\0') < 0 && nul.value.indexOf('\0') < 0,
                "NUL is stripped from field text");

        Field bidi = AutofillFields.normalize(List.of(new Field("‪‮", "0", repeat("\u0007", 99999))),
                COUNT, HINT, VALUE).get(0);
        check(bidi.value.length() == VALUE, "a giant control-character value passes only as capped display text");

        List<Field> withNulls = new ArrayList<>();
        withNulls.add(null);
        withNulls.add(new Field("", "", ""));
        withNulls.add(new Field("ok", "", ""));
        List<Field> clean = AutofillFields.normalize(withNulls, COUNT, HINT, VALUE);
        check(clean.size() == 1 && clean.get(0).hint.equals("ok"), "null and empty fields are dropped");
        check(AutofillFields.normalize(null, COUNT, HINT, VALUE).isEmpty(), "a null field list never crashes");
    }

    private static String repeat(String s, int n) {
        StringBuilder b = new StringBuilder(s.length() * n);
        for (int i = 0; i < n; i++) b.append(s);
        return b.toString();
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
