package app.popcan.device;

import java.util.List;
import java.util.Set;

public final class PrintTouchTest {
    private static void same(String what, Object got, Object want) {
        if (!got.equals(want)) throw new AssertionError(what + ": " + got + ", want " + want);
    }

    public static void main(String[] args) {
        PrintTouch t = new PrintTouch();
        same("nobody", t.pay(0, 1000), false);
        t.note(Set.of(0), 1000);
        same("another display", t.pay(2, 1500), false);
        same("a touch", t.pay(0, 2000), true);
        same("the same touch again", t.pay(0, 2001), false);
        t.note(Set.of(0), 3000);
        same("at the end", t.pay(0, 3000 + PrintTouch.WITHIN_MS), true);
        t.note(Set.of(0), 4000);
        same("too late", t.pay(0, 4001 + PrintTouch.WITHIN_MS), false);

        t.note(Set.of(0), 100_000);
        t.note(Set.of(0), 101_000);
        same("the first of two", t.pay(0, 102_000), true);
        same("the second of two", t.pay(0, 103_000), true);
        same("a third", t.pay(0, 103_001), false);
        for (int i = 0; i < 100; i++) t.note(Set.of(0), 200_000 + i);
        t.note(Set.of(5), 200_100);
        for (int i = 0; i < PrintTouch.MANY; i++) same("typed much, " + i, t.pay(0, 200_200), true);
        same("typed much, one more", t.pay(0, 200_200), false);
        same("beside much typing", t.pay(5, 200_200), true);

        t.note(Set.of(0, 3), 300_000);
        same("an app on two displays, elsewhere", t.pay(7, 300_001), false);
        same("an app on two displays", t.pay(3, 300_001), true);
        same("an app on two displays, once", t.pay(0, 300_002), false);
        t.undo(t.note(Set.of(0), 400_000));
        same("a refused call", t.pay(0, 400_001), false);

        for (String m : new String[] {"input.tap", "input.touch", "input.key", "ui.global", "display.launch", "browser.open", "ime.key", "ime.compose", "ime.delete"}) {
            same(m, PrintTouch.acts(m), true);
        }
        for (String m : new String[] {"ui.tree", "ui.watch", "display.screenshot", "web.snapshot", "ime.state", "ime.text", "ime.setInset", "ping"}) {
            same(m, PrintTouch.acts(m), false);
        }
        same("a finger goes down", PrintTouch.begins("input.touch", "", List.of("down", "move")), true);
        same("a finger goes on", PrintTouch.begins("input.touch", "", List.of("move", "up")), false);
        same("a key goes down", PrintTouch.begins("input.key", "down", List.of()), true);
        same("a key comes up", PrintTouch.begins("input.key", "up", List.of()), false);
        same("a key of the keyboard comes up", PrintTouch.begins("ime.key", "up", List.of()), false);
        same("a tap", PrintTouch.begins("input.tap", "", List.of()), true);
        same("no such display", PrintTouch.nothingDone("not_found"), true);
        same("an app that did not answer", PrintTouch.nothingDone("rejected"), false);
        System.out.println("PrintTouchTest ok");
    }
}
