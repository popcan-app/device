package app.popcan.device;

/** When what Android's accessibility client remembers of the screen is too old to answer from. */
final class CacheAge {
    static final long MAX_MS = 500;

    private long emptied = -MAX_MS;

    void emptied(long now) {
        emptied = now;
    }

    boolean old(long now) {
        return now - emptied >= MAX_MS;
    }
}
