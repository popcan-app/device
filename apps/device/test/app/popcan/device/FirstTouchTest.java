package app.popcan.device;

public final class FirstTouchTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (got == null ? want != null : !got.equals(want)) {
            failures++;
            System.err.println(what + ": got " + got + ", want " + want);
        }
    }

    private static String outcome(FirstTouch f, long ms) {
        try {
            f.await(ms);
            return "queued";
        } catch (Exception e) {
            return e.getMessage();
        }
    }

    public static void main(String[] args) throws Exception {
        FirstTouch f = new FirstTouch();
        check("nothing known in time", outcome(f, 1), "queued");
        f.failed(new Exception("refused"));
        check("refused", outcome(f, 1), "refused");

        f = new FirstTouch();
        f.landed();
        f.failed(new Exception("broken off later"));
        check("a failure after the first touch landed", outcome(f, 1), "queued");

        FirstTouch late = new FirstTouch();
        Thread t = new Thread(() -> late.failed(new Exception("refused")));
        t.start();
        check("refused while waiting", outcome(late, 10_000), "refused");
        t.join();

        if (failures > 0) System.exit(1);
        System.out.println("FirstTouchTest ok");
    }
}
