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

    /** Whether a login typed there can be bound to its place: an https site of our browser, or an app that is no browser and no part of Android. */
    static boolean savable(String packageName, Collection<String> signerHexHashes, String webDomain, boolean platform, boolean browser) {
        if (packageName == null || packageName.isEmpty() || signerHexHashes == null || signerHexHashes.isEmpty()) return false;
        if (TrustedChromium.matches(packageName, signerHexHashes)) return webDomain != null && webDomain.startsWith("https://");
        return !platform && !browser;
    }
}
