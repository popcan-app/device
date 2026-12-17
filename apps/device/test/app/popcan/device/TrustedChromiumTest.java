package app.popcan.device;

import java.util.List;

public final class TrustedChromiumTest {
    private static final String CERT = TrustedChromium.CERT_SHA256;
    private static final String OTHER = "0000000000000000000000000000000000000000000000000000000000000000";

    public static void main(String[] args) {
        check(TrustedChromium.matches("org.chromium.chrome", List.of(CERT)), "the pinned Popcan Chromium package and cert");
        check(TrustedChromium.matches("org.chromium.chrome", List.of(CERT.toUpperCase())), "cert hash compared case-insensitively");

        check(!TrustedChromium.matches("org.chromium.chrome", List.of(OTHER)), "a lookalike named org.chromium.chrome with a wrong cert");
        check(!TrustedChromium.matches("com.evil.browser", List.of(CERT)), "a foreign package even with the pinned cert");
        check(!TrustedChromium.matches("org.chromium.chrome", List.of(CERT, OTHER)), "an unexpected extra signer beside the pinned one");
        check(!TrustedChromium.matches("org.chromium.chrome", List.of(OTHER, CERT)), "the pinned cert among unexpected signers");
        check(!TrustedChromium.matches("org.chromium.chrome", List.of()), "no signers at all");
        check(!TrustedChromium.matches("org.chromium.chrome", null), "null signers");
        check(!TrustedChromium.matches(null, List.of(CERT)), "a null package");
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
