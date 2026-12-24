package app.popcan.device;

/** When a watcher looks again at a web view that has no page yet, so nothing has to sleep until it has one. */
final class EmptyPage {
    static final long AGAIN_MS = 300;
    static final long FIRST_MS = 5000;
    static final long WAIT_MS = 1500;
    static final long QUIET_MS = 10000;

    private long until;
    private long quiet;

    /** The wait before the next look, or -1 when none is due. first is a page nothing had asked for its tree before. */
    long next(boolean empty, boolean first, long now) {
        if (!empty) {
            until = quiet = 0;
            return -1;
        }
        if (first) {
            quiet = 0;
            until = now + FIRST_MS;
        } else if (now < quiet) {
            return -1;
        } else if (until == 0) {
            until = now + WAIT_MS;
        }
        if (now < until) return AGAIN_MS;
        until = 0;
        quiet = now + QUIET_MS;
        return -1;
    }
}
