package app.popcan.device;

public final class StillKeyframeTest {
    private static int failures;

    private static void check(String what, boolean got, boolean want) {
        if (got != want) {
            failures++;
            System.out.println("FAIL " + what + ": got " + got + ", want " + want);
        }
    }

    private static StillKeyframe streaming() {
        StillKeyframe k = new StillKeyframe();
        k.encoderStarted();
        k.frame(0, true);
        return k;
    }

    public static void main(String[] args) {
        StillKeyframe k = streaming();
        check("nobody asked", k.restart(100_000), false);

        k.asked(100_000);
        check("the display gets a moment to draw", k.restart(100_399), false);
        k.asked(100_300);
        check("asking again does not postpone it", k.restart(100_400), true);
        k.encoderStarted();
        check("a new encoder is given time for its first frame", k.restart(110_000), false);
        k.frame(110_050, true);
        check("the new encoder's keyframe answers the request", k.restart(120_000), false);

        k = streaming();
        k.asked(5_000);
        k.frame(5_300, false);
        check("a drawing display brings the keyframe itself", k.restart(5_600), false);
        k.frame(5_650, true);
        check("and nothing is restarted after it", k.restart(9_000), false);

        k = streaming();
        k.asked(5_000);
        k.frame(5_100, false);
        check("a display that stops drawing before the keyframe", k.restart(5_500), true);
        k.encoderStarted();
        k.frame(5_700, true);
        k.asked(5_750);
        check("restarts are a second apart", k.restart(6_499), false);
        check("but a later request is not lost", k.restart(6_500), true);

        k = new StillKeyframe();
        k.encoderStarted();
        k.asked(0);
        check("a display nothing has drawn on", k.restart(60_000), false);

        if (failures > 0) {
            System.out.println(failures + " failures");
            System.exit(1);
        }
        System.out.println("StillKeyframeTest ok");
    }
}
