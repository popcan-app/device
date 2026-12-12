package app.popcan.device;

import java.util.List;

public final class OcclusionTest {
    private static int failures;

    public static void main(String[] args) {
        Occlusion.Found f = Occlusion.parse(List.of(
                "Untrusted touch due to occlusion by /1000",
                "Stack of obscuring windows during untrusted touch (540.0, 1679.0):",
                "    * package=/1000, id=153, mode=BLOCK_UNTRUSTED, alpha=0.52, frame=[0,0][1080,2400], touchableRegion=<empty>, window={Dim Layer for - Task=42#153}, inputConfig={NO_INPUT_CHANNEL}, hasToken=false, applicationInfo.name=, applicationInfo.token=<null>",
                "    * [TOUCHED] package=lt.example.app/10075, id=144, mode=BLOCK_UNTRUSTED, alpha=1.00, frame=[0,0][1080,2400], touchableRegion=[0,0][1080,2400], window={acc7118 lt.example.app/lt.example.app.MainActivity}, inputConfig={DUPLICATE_TOUCH_TO_WALLPAPER}, hasToken=true, applicationInfo.name=ActivityRecord{a}, applicationInfo.token=0x1",
                "Dropping untrusted touch event due to /1000"));
        check("uid", f == null ? null : f.uid, 1000);
        check("package", f == null ? null : f.pkg, "");
        check("window", f == null ? null : f.window, "Dim Layer for - Task=42#153");
        check("message", f == null ? null : Occlusion.describe(f, 1000),
                "Android dropped the touch as untrusted for 1000 ms: window \"Dim Layer for - Task=42#153\" of uid 1000 covers that point");

        f = Occlusion.parse(List.of(
                "Untrusted touch due to occlusion by com.overlay/10090 (obscuring opacity = 0.90, maximum allowed = 0.80)",
                "Stack of obscuring windows during untrusted touch (10.0, 10.0):",
                "    * package=com.overlay/10090, id=9, mode=USE_OPACITY, alpha=0.90, frame=[0,0][10,10], touchableRegion=<empty>, window={Bad\nName}, inputConfig={NOT_TOUCHABLE}, hasToken=true, applicationInfo.name=, applicationInfo.token=<null>",
                "Dropping untrusted touch event due to com.overlay/10090",
                "Dropping untrusted touch event due to /1000"));
        check("last drop wins, its window unknown", f == null ? null : f.pkg + "/" + f.uid + " [" + f.window + "]", "/1000 []");
        check("message without a window", f == null ? null : Occlusion.describe(f, 1000),
                "Android dropped the touch as untrusted for 1000 ms: a window of uid 1000 covers that point");

        f = Occlusion.parse(List.of(
                "Stack of obscuring windows during untrusted touch (10.0, 10.0):",
                "    * package=com.overlay/10090, id=9, mode=USE_OPACITY, alpha=0.90, frame=[0,0][10,10], touchableRegion=<empty>, window={Bad\nName}, inputConfig={NOT_TOUCHABLE}, hasToken=true, applicationInfo.name=, applicationInfo.token=<null>",
                "Dropping untrusted touch event due to com.overlay/10090"));
        check("control characters cleaned", f == null ? null : f.window, "Bad Name");
        check("package named", f == null ? null : Occlusion.describe(f, 500),
                "Android dropped the touch as untrusted for 500 ms: window \"Bad Name\" of com.overlay (uid 10090) covers that point");

        check("nothing dropped", Occlusion.parse(List.of("Dropping event because no targets were found: MotionEvent(...)")), null);
        check("bad uid", Occlusion.parse(List.of("Dropping untrusted touch event due to x/abc")), null);
        check("long names cut", Occlusion.clean("x".repeat(500)).length(), 128);

        if (failures > 0) {
            System.err.println(failures + " failures");
            System.exit(1);
        }
        System.out.println("OcclusionTest ok");
    }

    private static void check(String name, Object got, Object want) {
        if (want == null ? got != null : !want.equals(got)) {
            failures++;
            System.err.println(name + ": got [" + got + "], want [" + want + "]");
        }
    }
}
