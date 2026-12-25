package com.android.server.storage;

public final class PopcanStorageTest {
    public static void main(String[] args) {
        long total = 0, last = 0;
        for (int i = 0; i < PopcanStorage.RETRIES; i++) {
            long wait = PopcanStorage.pause(i);
            check(wait > last, "each wait is longer");
            total += last = wait;
        }
        check(total < 10_000, "a mount is tried again for " + total + " ms");
        check(PopcanStorage.pause(PopcanStorage.RETRIES) < 0 && PopcanStorage.pause(PopcanStorage.RETRIES + 1) < 0, "the tries end");
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
