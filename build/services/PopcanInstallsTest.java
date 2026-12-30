package com.android.server.pm;

public final class PopcanInstallsTest {
    public static void main(String[] args) {
        int asked = PopcanInstalls.REQUEST_DOWNGRADE | 2;
        check(PopcanInstalls.allowed(asked, true) == (asked | PopcanInstalls.ALLOW_DOWNGRADE), "the system app may go back to an older version");
        check(PopcanInstalls.allowed(asked, false) == asked, "another installer may not");
        check(PopcanInstalls.allowed(2, true) == 2, "nobody asked");
    }

    private static void check(boolean ok, String what) {
        if (!ok) throw new AssertionError(what);
    }
}
