package app.popcan.device;

public final class PrintTouchTest {
    private static void same(String what, Object got, Object want) {
        if (!got.equals(want)) throw new AssertionError(what + ": " + got + ", want " + want);
    }

    public static void main(String[] args) {
        PrintTouch t = new PrintTouch();
        same("nobody", t.pay(0, 1000), false);
        t.note(0, 1000);
        same("another display", t.pay(2, 1500), false);
        same("a touch", t.pay(0, 2000), true);
        same("the same touch again", t.pay(0, 2001), false);
        t.note(0, 3000);
        same("at the end", t.pay(0, 3000 + PrintTouch.WITHIN_MS), true);
        t.note(0, 4000);
        same("too late", t.pay(0, 4001 + PrintTouch.WITHIN_MS), false);
        t.note(PrintTouch.ANYWHERE, 100_000);
        same("a call that names no display", t.pay(7, 100_001), true);
        same("once too", t.pay(0, 100_002), false);
        for (String m : new String[] {"input.tap", "input.touch", "input.key", "ui.act", "display.launch", "browser.open", "web.navigate", "ime.key"}) {
            same(m, PrintTouch.acts(m), true);
        }
        for (String m : new String[] {"ui.tree", "ui.watch", "display.screenshot", "web.snapshot", "ime.state", "ime.setInset", "ping"}) {
            same(m, PrintTouch.acts(m), false);
        }
        same("main display", PrintTouch.display("input.tap", null), 0);
        same("named display", PrintTouch.display("ui.act", 3), 3);
        same("no display", PrintTouch.display("web.navigate", null), PrintTouch.ANYWHERE);
        System.out.println("PrintTouchTest ok");
    }
}
