package app.popcan.device;

import app.popcan.device.AutofillEntries.Entry;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;

public final class AutofillEntriesTest {
    private static final int COUNT = 50;
    private static final int ID = 256;
    private static final int TEXT = 16 * 1024;

    public static void main(String[] args) {
        List<Entry> many = new ArrayList<>();
        for (int i = 0; i < 200; i++) many.add(new Entry("id" + i, "l", "u"));
        check(AutofillEntries.normalize(many, COUNT, ID, TEXT, TEXT).size() == COUNT, "the entry count is truncated");

        check(AutofillEntries.normalize(Arrays.asList(new Entry(null, "l", "u")), COUNT, ID, TEXT, TEXT).isEmpty(),
                "an entry with a missing id is dropped");
        check(AutofillEntries.normalize(List.of(new Entry("", "l", "u")), COUNT, ID, TEXT, TEXT).isEmpty(),
                "an entry with an empty id is dropped");
        check(AutofillEntries.normalize(List.of(new Entry("\0", "l", "u")), COUNT, ID, TEXT, TEXT).isEmpty(),
                "an entry whose id is only NUL is dropped");
        check(AutofillEntries.normalize(List.of(new Entry(repeat("i", 9999), "l", "u")), COUNT, ID, TEXT, TEXT).isEmpty(),
                "an entry with an oversized id is dropped");

        Entry capped = AutofillEntries.normalize(List.of(new Entry("id", repeat("L", 99999), repeat("U", 99999))),
                COUNT, ID, 10, 20).get(0);
        check(capped.label.length() == 10 && capped.username.length() == 20, "a giant label and username are capped");

        List<Entry> mixed = new ArrayList<>();
        mixed.add(null);
        mixed.add(new Entry("a", "la", "ua"));
        mixed.add(new Entry("a", "la2", "ua2"));
        mixed.add(new Entry(null, "x", "y"));
        List<Entry> out = AutofillEntries.normalize(mixed, COUNT, ID, TEXT, TEXT);
        check(out.size() == 2, "null and missing-id entries are dropped while duplicates never crash");

        check(AutofillEntries.normalize(null, COUNT, ID, TEXT, TEXT).isEmpty(), "a null entry list never crashes");
        Entry nulls = AutofillEntries.normalize(List.of(new Entry("id", "a\0b", "c\0d")), COUNT, ID, TEXT, TEXT).get(0);
        check(nulls.label.indexOf('\0') < 0 && nulls.username.indexOf('\0') < 0, "NUL is stripped from the label and username");

        String carol = AutofillEntries.title(new Entry("a", "Trial Shop", "carol")), erin = AutofillEntries.title(new Entry("b", "Trial Shop", "erin"));
        check(carol.equals("\u2068Trial Shop\u2069 \u00b7 \u2068carol\u2069"), "the user name stands beside the label");
        check(!carol.equals(erin), "two logins of one app look different");
        check(AutofillEntries.title(new Entry("a", "", "carol")).equals("\u2068carol\u2069"), "a login without a label shows its user name");
        check(AutofillEntries.title(new Entry("a", "Trial Shop", "")).equals("\u2068Trial Shop\u2069"), "a login without a user name shows its label");
        check(AutofillEntries.title(new Entry("a", "carol", "carol")).equals("\u2068carol\u2069"), "the same text is not shown twice");
        check(AutofillEntries.title(new Entry("a", "x\u2069\u2067", "y")).equals("\u2068x\u2069 \u00b7 \u2068y\u2069"), "a label cannot leave its isolation");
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
