package app.popcan.device;

/**
 * Android locks a stopped profile's storage a moment after the stop. A start in that moment unlocks it first, loses it
 * to the late lock, and Android leaves the profile running and locked for good.
 */
final class LockedAgain {
    static final long WAIT_MS = 500;
    private long since = -1;

    boolean unlockNow(long now, boolean runningWithoutKey) {
        if (!runningWithoutKey) {
            since = -1;
            return false;
        }
        if (since < 0) since = now;
        if (now - since < WAIT_MS) return false;
        since = now;
        return true;
    }
}
