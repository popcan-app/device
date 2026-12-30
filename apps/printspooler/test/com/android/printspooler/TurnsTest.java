package com.android.printspooler;

import java.util.List;

public final class TurnsTest {
    private static void same(String what, Object got, Object want) {
        if (got == null ? want != null : !got.equals(want)) throw new AssertionError(what + ": " + got + ", want " + want);
    }

    public static void main(String[] args) {
        Turns<String> t = new Turns<>();
        same("first", t.enter("a", "a0", 0), Turns.Turn.NOW);
        for (int i = 1; i <= Turns.WAITING; i++) same("waits", t.enter("a", "a" + i, 0), Turns.Turn.LATER);
        same("full", t.enter("a", "a9", 0), Turns.Turn.FULL);
        same("another app", t.enter("b", "b0", 0), Turns.Turn.NOW);
        same("another app ends", t.free("b", "b0"), null);
        same("leaves", t.leave("a", "a1"), true);
        same("left already", t.leave("a", "a1"), false);
        same("runs, so does not leave", t.leave("a", "a0"), false);
        same("nobody else gives the turn on", t.free("a", "a2"), null);
        same("next", t.free("a", "a0"), "a2");
        same("not twice", t.free("a", "a0"), null);
        same("runs, so nobody is stuck", t.stuck("a", "a2"), List.of());

        t.ended("a", "a2", 1000);
        same("the app still writes", t.enter("a", "late", 2000), Turns.Turn.LATER);
        same("answers", t.free("a", "a2"), "a3");
        t.ended("a", "a3", 5000);
        same("stuck", t.stuck("a", "a3"), List.of("a4", "a5", "a6", "a7", "a8", "late"));
        same("still stuck", t.enter("a", "x", 5000 + Turns.PATIENCE_MS), Turns.Turn.STUCK);
        same("in use", t.idle(), false);
        same("a new process", t.free("a", "a3"), null);
        same("idle", t.idle(), true);
        same("prints again", t.enter("a", "y", 5001 + Turns.PATIENCE_MS), Turns.Turn.NOW);
        System.out.println("TurnsTest ok");
    }
}
