package app.popcan.device;

import java.util.Collection;

/** The key Android itself is signed with here is AOSP's published one, so whoever has it says nothing about an app. */
final class PlatformApps {
    private PlatformApps() {}

    static String refusal(String sharedUserId, Collection<String> signers, Collection<String> platform) {
        if (platform.isEmpty()) return "the platform's certificate is unknown";
        if (sharedUserId != null && sharedUserId.startsWith("android.uid.")) return "an app can't join the platform's user " + sharedUserId;
        for (String s : signers) if (platform.contains(s)) return "an app can't be signed with Android's own platform key";
        return null;
    }
}
