package app.popcan.device;

import java.util.List;

public final class AutofillIdentityTest {
    private static final String CERT = TrustedChromium.CERT_SHA256;
    private static final String OTHER = "0000000000000000000000000000000000000000000000000000000000000000";

    public static void main(String[] args) {
        check(AutofillIdentity.webDomain("org.chromium.chrome", List.of(CERT), "https://example.com").equals("https://example.com"),
                "the trusted Popcan Chromium keeps its web domain");
        check(AutofillIdentity.webDomain("org.chromium.chrome", List.of(CERT.toUpperCase()), "example.org").equals("example.org"),
                "cert compared case-insensitively still keeps the domain");

        check(AutofillIdentity.webDomain("com.evil.browser", List.of(CERT), "https://example.com").isEmpty(),
                "a foreign package even with the pinned cert is stripped");
        check(AutofillIdentity.webDomain("org.chromium.chrome", List.of(OTHER), "https://example.com").isEmpty(),
                "a lookalike named org.chromium.chrome with a wrong cert is stripped");
        check(AutofillIdentity.webDomain("org.chromium.chrome", List.of(CERT, OTHER), "https://example.com").isEmpty(),
                "an extra signer beside the pinned one is stripped");
        check(AutofillIdentity.webDomain("org.chromium.chrome", List.of(), "https://example.com").isEmpty(),
                "no signers means no web domain");
        check(AutofillIdentity.webDomain("org.chromium.chrome", null, "https://example.com").isEmpty(),
                "null signers means no web domain");
        check(AutofillIdentity.webDomain(null, List.of(CERT), "https://example.com").isEmpty(),
                "a null package means no web domain");

        check(AutofillIdentity.webDomain("org.chromium.chrome", List.of(CERT), null).isEmpty(),
                "an absent candidate stays empty even for Chromium");
        check(AutofillIdentity.webDomain("org.chromium.chrome", List.of(CERT), "   ").isEmpty(),
                "a blank candidate stays empty even for Chromium");

        List<String> real = List.of(OTHER);
        check(AutofillIdentity.webDomain("com.example.app", real, "https://evil.example").isEmpty(),
                "a non-matching app yields no web domain");
        check(real.equals(List.of(OTHER)), "the real signers of a non-matching app are left intact");

        check(AutofillIdentity.savable("org.chromium.chrome", List.of(CERT), "https://example.com", false, true), "a site of our browser");
        check(!AutofillIdentity.savable("org.chromium.chrome", List.of(CERT), "http://example.com", false, true), "a site anyone on the way can read");
        check(!AutofillIdentity.savable("org.chromium.chrome", List.of(CERT), "", false, true), "our browser without a site");
        check(!AutofillIdentity.savable("org.chromium.chrome", List.of(OTHER), "https://example.com", false, true), "another browser under its name");
        check(AutofillIdentity.savable("com.example.app", real, "", false, false), "an app");
        check(!AutofillIdentity.savable("com.example.browser", real, "", false, true), "another browser: its login would be offered on every site");
        check(!AutofillIdentity.savable("com.android.settings", real, "", true, false), "Android itself");
        check(!AutofillIdentity.savable("com.example.app", List.of(), "", false, false), "an app without signers");
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
