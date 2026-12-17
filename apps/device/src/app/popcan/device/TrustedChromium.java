package app.popcan.device;

import java.util.Collection;

final class TrustedChromium {
    static final String PACKAGE = "org.chromium.chrome";
    static final String CERT_SHA256 = "4871ef537b081d9d6eae6aec353d7eac91df3a75c8485b3a3b6ffa49ce06c334";

    private TrustedChromium() {}

    static boolean matches(String packageName, Collection<String> currentSignerHashes) {
        if (!PACKAGE.equals(packageName) || currentSignerHashes == null || currentSignerHashes.isEmpty()) return false;
        for (String h : currentSignerHashes) {
            if (!CERT_SHA256.equalsIgnoreCase(h)) return false;
        }
        return true;
    }
}
