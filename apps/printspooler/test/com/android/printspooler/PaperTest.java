package com.android.printspooler;

import java.nio.charset.StandardCharsets;

public final class PaperTest {
    private static void same(String what, Object got, Object want) {
        if (!got.equals(want)) throw new AssertionError(what + ": " + got + ", want " + want);
    }

    private static byte[] b(String s) {
        return s.getBytes(StandardCharsets.ISO_8859_1);
    }

    public static void main(String[] args) {
        same("plain", Paper.name("Invoice 12"), "Invoice 12");
        same("ending", Paper.name("Invoice.PDF"), "Invoice");
        same("path", Paper.name("../../etc/passwd"), "etc passwd");
        same("hidden", Paper.name("...hidden."), "hidden");
        same("lines", Paper.name(" a\n\tb\u0000c\u202Egpj "), "a b c gpj");
        same("address", Paper.name("https://example.com/a?b=c"), "https example.com a b=c");
        same("second", Paper.name("  ", null, "/", "Bill"), "Bill");
        same("none", Paper.name(null, "", ".pdf", "\uD800"), "Document");
        same("other scripts", Paper.name("\u8ACB\u6C42\u66F8 \u2116 7 \uD83D\uDCC4"), "\u8ACB\u6C42\u66F8 \u2116 7 \uD83D\uDCC4");
        same("long", Paper.name("x".repeat(500)).length(), Paper.MAX_NAME);
        String wide = Paper.name("\uD83D\uDCC4".repeat(500));
        same("bytes", wide.getBytes(StandardCharsets.UTF_8).length, 200);
        same("A4", Paper.letter("DE"), false);
        same("no region", Paper.letter(""), false);
        same("Letter", Paper.letter("US"), true);
        same("pdf", Paper.pdf(b("%PDF-1.4\n"), b("trailer\n%%EOF\n")), true);
        same("name", Paper.named("Bill.pdf", "Bill"), true);
        same("name taken", Paper.named("Bill (31).pdf", "Bill"), true);
        same("name taken often", Paper.named("Bill 1798650000000.pdf", "Bill"), true);
        same("longer name", Paper.named("Bill 12.pdf", "Bill"), false);
        same("other name", Paper.named("Letter.pdf", "Bill"), false);
        same("cut", Paper.pdf(b("%PDF-1.4\n"), b("stream")), false);
        same("rubbish", Paper.pdf(b("rubbish"), b("rubbish")), false);
        System.out.println("PaperTest ok");
    }
}
