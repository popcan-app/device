package app.popcan.device;

final class StillKeyframe {
    static final long WAIT_MS = 400;
    static final long GAP_MS = 1000;

    private boolean pending, sent;
    private long quietSince;
    private long restarted = Long.MIN_VALUE / 2;

    void encoderStarted() {
        sent = false;
    }

    void asked(long now) {
        if (pending) return;
        pending = true;
        quietSince = now;
    }

    void frame(long now, boolean key) {
        sent = true;
        quietSince = now;
        if (key) pending = false;
    }

    boolean restart(long now) {
        if (!pending || !sent || now - quietSince < WAIT_MS || now - restarted < GAP_MS) return false;
        restarted = now;
        return true;
    }
}
