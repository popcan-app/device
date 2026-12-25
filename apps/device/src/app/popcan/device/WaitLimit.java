package app.popcan.device;

/** The end of a wait. The first look that Android gave no answer for its whole limit is not held against it. */
final class WaitLimit {
    static final long UNANSWERED_MS = 5000;

    private long end;
    private boolean excused;

    WaitLimit(long end) {
        this.end = end;
    }

    boolean excuses(long start, long now) {
        if (excused || now - start < UNANSWERED_MS) return false;
        excused = true;
        end += now - start;
        return true;
    }

    boolean over(long now) {
        return now > end;
    }
}
