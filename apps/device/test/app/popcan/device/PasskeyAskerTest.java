package app.popcan.device;

import app.popcan.device.PasskeyAsker.Proc;
import app.popcan.device.PasskeyAsker.Task;
import java.util.List;

public final class PasskeyAskerTest {
    private static final int APP = 10075, CLONE = 1010075, OTHER = 10080;
    private static final Task HOME = new Task(1, 0, "app.popcan.device", "android.intent.action.MAIN");

    public static void main(String[] args) {
        List<Proc> start = List.of(new Proc(10, APP, 200), new Proc(11, APP, 125), new Proc(12, CLONE, 100), new Proc(13, OTHER, 100));
        PasskeyAsker a = new PasskeyAsker(APP, start, List.of(HOME));
        check(a.waits(start, List.of(HOME)), "an app that runs waits");
        check(a.waits(List.of(new Proc(10, APP, 400)), List.of(HOME)), "an app in the background still waits");
        check(!a.waits(List.of(), List.of(HOME)), "a dead app does not wait");
        check(!a.waits(List.of(new Proc(11, APP, 125)), List.of(HOME)), "a service that outlives the window does not wait");
        check(!a.waits(List.of(new Proc(20, APP, 100)), List.of(HOME)), "an app started again does not wait for the old question");
        check(!a.waits(List.of(new Proc(10, OTHER, 100)), List.of(HOME)), "another app with the old process id does not wait");
        check(!a.waits(List.of(new Proc(12, CLONE, 100)), List.of(HOME)), "a clone does not wait for the main user's app");

        Task taken = new Task(5, 0, PasskeyAsker.SELECTOR, null);
        check(!a.waits(start, List.of(HOME, taken)), "a request the app took back is over");
        check(a.waits(start, List.of(HOME, new Task(5, 0, PasskeyAsker.SELECTOR, "3f0c"))), "a selector of another request changes nothing");
        check(a.waits(start, List.of(HOME, new Task(5, 10, PasskeyAsker.SELECTOR, null))), "a request taken back in a clone changes nothing here");
        check(new PasskeyAsker(APP, start, List.of(HOME, taken)).waits(start, List.of(HOME, taken)), "a request taken back earlier changes nothing");
        check(!new PasskeyAsker(CLONE, start, List.of()).waits(start, List.of(new Task(5, 10, PasskeyAsker.SELECTOR, ""))), "a clone's own request can be taken back");

        List<Proc> hidden = List.of(new Proc(11, APP, 300));
        check(new PasskeyAsker(APP, hidden, List.of()).waits(hidden, List.of()), "an app with no process on the screen counts by those it has");
        check(!new PasskeyAsker(APP, List.of(), List.of()).waits(List.of(), List.of()), "an app dead before the question never waits");
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
