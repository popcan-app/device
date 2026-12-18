package app.popcan.device;

import java.util.Collection;

final class AutofillIdentity {
    private AutofillIdentity() {}

    static String webDomain(String packageName, Collection<String> signerHexHashes, String candidate) {
        if (candidate == null) return "";
        String d = candidate.replace("\0", "").trim();
        if (d.isEmpty()) return "";
        if (!TrustedChromium.matches(packageName, signerHexHashes)) return "";
        return d;
    }
}
