package com.android.server.pm;

public final class PopcanServicesTest {
    private static final String GMS = "com.google.android.gms", VENDING = "com.android.vending", STORE = "app.popcan.store", OTHER = "com.example.app";
    private static final int DEFAULT = 0, ENABLED = 1, DISABLED = 2, DISABLED_USER = 3;

    public static void main(String[] args) {
        for (String pkg : new String[] {GMS, VENDING, STORE}) {
            check(PopcanServices.managed(pkg), pkg + " is managed");
            check(!PopcanServices.word(pkg, false, false), pkg + " is off without a word");
            check(PopcanServices.blocked(pkg, false, false), "others can't switch " + pkg);
            check(!PopcanServices.blocked(pkg, false, true), "the system app switches " + pkg);
            check(!PopcanServices.blocked(pkg, true, false), pkg + " keeps switching its own components");
        }
        check(!PopcanServices.managed(OTHER) && !PopcanServices.managed(null) && !PopcanServices.blocked(OTHER, false, false), "other apps stay free");
        check(PopcanServices.word(GMS, true, false) && PopcanServices.word(VENDING, true, false) && !PopcanServices.word(STORE, true, false), "microg's word");
        check(!PopcanServices.word(GMS, false, true) && !PopcanServices.word(VENDING, false, true) && PopcanServices.word(STORE, false, true), "the store's word");
        for (String pkg : new String[] {GMS, VENDING}) {
            check(PopcanServices.signs(pkg, false, true, ENABLED), pkg + " signs while on");
            for (int state : new int[] {DEFAULT, DISABLED, DISABLED_USER}) {
                check(!PopcanServices.signs(pkg, true, true, state), pkg + " doesn't sign in state " + state);
            }
            check(!PopcanServices.signs(pkg, true, false, ENABLED), "an installed " + pkg + " doesn't sign");
        }
        check(!PopcanServices.signs(STORE, false, true, ENABLED), "the store doesn't sign");
        check(PopcanServices.signs(OTHER, true, false, DEFAULT) && !PopcanServices.signs(OTHER, false, false, ENABLED), "other apps follow signatures.set");
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
