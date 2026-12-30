package com.android.printspooler;

import java.util.Set;

/** What a printed document is called and on which paper, without anything of Android. */
final class Paper {
    static final int MAX_NAME = 120;
    private static final int MAX_BYTES = 200;
    private static final Set<String> LETTER = Set.of("BZ", "CA", "CL", "CO", "CR", "GT", "MX", "NI", "PA", "PH", "PR", "SV", "US", "VE");

    private Paper() {}

    static boolean letter(String country) {
        return LETTER.contains(country);
    }

    /** The first of the names with something left once it is safe as a file's name. */
    static String name(String... from) {
        for (String s : from) {
            String safe = s == null ? "" : safe(s);
            if (!safe.isEmpty()) return safe;
        }
        return "Document";
    }

    private static String safe(String s) {
        StringBuilder b = new StringBuilder();
        int bytes = 0;
        for (int i = 0, n = 0, c; i < s.length() && n < MAX_NAME; i += Character.charCount(c), n++) {
            c = s.codePointAt(i);
            int type = Character.getType(c);
            boolean bad = type == Character.CONTROL || type == Character.FORMAT || type == Character.SURROGATE || type == Character.UNASSIGNED
                    || type == Character.PRIVATE_USE || type == Character.LINE_SEPARATOR || type == Character.PARAGRAPH_SEPARATOR
                    || "/\\:*?\"<>|".indexOf(c) >= 0;
            if (bad || Character.isWhitespace(c)) c = ' ';
            if (c == ' ' && (b.length() == 0 || b.charAt(b.length() - 1) == ' ')) {
                c = s.codePointAt(i);
                continue;
            }
            bytes += c < 0x80 ? 1 : c < 0x800 ? 2 : c < 0x10000 ? 3 : 4;
            if (bytes > MAX_BYTES) break;
            b.appendCodePoint(c);
            c = s.codePointAt(i);
        }
        String out = b.toString().trim();
        if (out.toLowerCase(java.util.Locale.ROOT).endsWith(".pdf")) out = out.substring(0, out.length() - 4);
        int from = 0, to = out.length();
        while (from < to && (out.charAt(from) == '.' || out.charAt(from) == ' ')) from++;
        while (to > from && (out.charAt(to - 1) == '.' || out.charAt(to - 1) == ' ')) to--;
        return out.substring(from, to);
    }

    /** Whether a file has this name, also with what is added when the name is taken. */
    static boolean named(String file, String name) {
        return file != null && file.startsWith(name) && file.substring(name.length()).matches("( \\(\\d+\\)| \\d{13})?( \\(\\d+\\))?\\.pdf");
    }

    static boolean pdf(byte[] head, byte[] tail) {
        return holds(head, "%PDF-") && holds(tail, "%%EOF");
    }

    private static boolean holds(byte[] b, String what) {
        return new String(b, java.nio.charset.StandardCharsets.ISO_8859_1).contains(what);
    }
}
