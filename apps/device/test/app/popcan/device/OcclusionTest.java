package app.popcan.device;

import java.util.List;

public final class OcclusionTest {
    private static int failures;

    public static void main(String[] args) {
        Pointers.P[] at = {new Pointers.P(0, 540, 1679)};
        String dim = "    * package=/1000, id=153, mode=BLOCK_UNTRUSTED, alpha=0.52, frame=[0,0][1080,2400], touchableRegion=<empty>, window={Dim Layer for - Task=42#153}, inputConfig={NO_INPUT_CHANNEL}, hasToken=false, applicationInfo.name=, applicationInfo.token=<null>";
        String touched = "    * [TOUCHED] package=lt.example.app/10075, id=144, mode=BLOCK_UNTRUSTED, alpha=1.00, frame=[0,0][1080,2400], touchableRegion=[0,0][1080,2400], window={acc7118 lt.example.app/lt.example.app.MainActivity}, inputConfig={DUPLICATE_TOUCH_TO_WALLPAPER}, hasToken=true, applicationInfo.name=ActivityRecord{a}, applicationInfo.token=0x1";
        String overlay = "    * package=com.overlay/10090, id=9, mode=USE_OPACITY, alpha=0.90, frame=[0,0][10,10], touchableRegion=<empty>, window={Bad\nName}, inputConfig={NOT_TOUCHABLE}, hasToken=true, applicationInfo.name=, applicationInfo.token=<null>";
        Occlusion.Found f = Occlusion.find(List.of(
                "Untrusted touch due to occlusion by /1000",
                "Stack of obscuring windows during untrusted touch (540.0, 1679.0):",
                dim, touched,
                "Dropping untrusted touch event due to /1000"), at);
        check("uid", f == null ? null : f.uid, 1000);
        check("package", f == null ? null : f.pkg, "");
        check("window", f == null ? null : f.window, "Dim Layer for - Task=42#153");
        check("message", f == null ? null : Occlusion.describe(f),
                "Android dropped the touch as untrusted: window \"Dim Layer for - Task=42#153\" of uid 1000 covers that point");

        f = Occlusion.find(List.of(
                "Stack of obscuring windows during untrusted touch (540.0, 1679.0):",
                dim, touched,
                "Dropping untrusted touch event due to /1000",
                "Stack of obscuring windows during untrusted touch (10.0, 10.0):",
                overlay,
                "Dropping untrusted touch event due to com.overlay/10090"), at);
        check("the drop at this point wins over a later one elsewhere", f == null ? null : f.pkg + "/" + f.uid, "/1000");

        f = Occlusion.find(List.of(
                "Stack of obscuring windows during untrusted touch (10.0, 10.0):",
                overlay,
                "Dropping untrusted touch event due to com.overlay/10090",
                "Stack of obscuring windows during untrusted touch (540.0, 1679.0):",
                dim, touched,
                "Dropping untrusted touch event due to /1000"), new Pointers.P[] {new Pointers.P(0, 10, 10)});
        check("an earlier drop at this point wins over a later one elsewhere", f == null ? null : f.pkg + "/" + f.uid, "com.overlay/10090");

        f = Occlusion.find(List.of(
                "Stack of obscuring windows during untrusted touch (10.0, 10.0):",
                overlay,
                "Dropping untrusted touch event due to com.overlay/10090",
                "Stack of obscuring windows during untrusted touch (20.0, 20.0):",
                dim,
                "Dropping untrusted touch event due to /1000"), at);
        check("drops elsewhere that disagree name nothing", f, null);

        f = Occlusion.find(List.of(
                "Untrusted touch due to occlusion by com.overlay/10090 (obscuring opacity = 0.90, maximum allowed = 0.80)",
                "Dropping untrusted touch event due to com.overlay/10090",
                "Dropping untrusted touch event due to com.overlay/10090"), at);
        check("drops without a stack that agree", f == null ? null : f.pkg + "/" + f.uid + " [" + f.window + "]", "com.overlay/10090 []");
        check("message without a window", f == null ? null : Occlusion.describe(f),
                "Android dropped the touch as untrusted: a window of com.overlay (uid 10090) covers that point");

        f = Occlusion.find(List.of(
                "Stack of obscuring windows during untrusted touch (10.0, 10.0):",
                overlay,
                "Dropping untrusted touch event due to com.overlay/10090"), new Pointers.P[] {new Pointers.P(0, 10, 10)});
        check("control characters cleaned", f == null ? null : f.window, "Bad Name");
        check("package named", f == null ? null : Occlusion.describe(f),
                "Android dropped the touch as untrusted: window \"Bad Name\" of com.overlay (uid 10090) covers that point");

        String unconnected = "Not sending touch to 3b16af lt.example.app/lt.example.app.MainActivity because there's no corresponding connection";
        check("a removed window", Occlusion.gone(List.of(unconnected, unconnected)), true);
        check("nothing logged is no removed window", Occlusion.gone(List.of()), false);
        check("a drop anywhere is no removed window", Occlusion.gone(List.of(unconnected,
                "Stack of obscuring windows during untrusted touch (10.0, 10.0):", overlay, "Dropping untrusted touch event due to com.overlay/10090")), false);
        check("an occlusion line is no removed window", Occlusion.gone(List.of(
                "Untrusted touch due to occlusion by com.overlay/10090 (obscuring opacity = 0.90, maximum allowed = 0.80)", unconnected)), false);

        String sink = "e8f950c ActivityRecordInputSink lt.example.app/.MainActivity";
        String misdirected = "Dropping injected touch event: Injected event targeted at uid 10075 would be dispatched to window '" + sink + "' owned by uid 1000.";
        String sinking = "Not sending touch gesture to " + sink + " because it has config NO_INPUT_CHANNEL";
        check("only the app's sink", Occlusion.starting(List.of(misdirected, sinking, sinking)), true);
        check("a sink is no removed window", Occlusion.gone(List.of(misdirected, sinking, sinking)), false);
        check("nothing logged is no sink", Occlusion.starting(List.of()), false);
        check("a removed window is no sink", Occlusion.starting(List.of(unconnected)), false);
        check("another window came after the sink", Occlusion.starting(List.of(misdirected, sinking,
                "Dropping injected touch event: Injected event targeted at uid 10075 would be dispatched to window 'a1 Dialog' owned by uid 1000.")), false);
        check("an app's window named like a sink", Occlusion.starting(List.of(misdirected, sinking,
                "Dropping injected touch event: Injected event targeted at uid 10075 would be dispatched to window 'a1 ActivityRecordInputSink x' owned by uid 10090.")), false);
        String nothing = "Dropping injected touch event: No valid window target for injection into uid 10075.";
        check("no window between the last app's sink and the next app", Occlusion.starting(List.of(misdirected, sinking, misdirected, nothing)), true);
        check("no window at the first try", Occlusion.starting(List.of(nothing)), true);
        check("another window came after the gap", Occlusion.starting(List.of(misdirected, nothing,
                "Dropping injected touch event: Injected event targeted at uid 10075 would be dispatched to window 'a1 Dialog' owned by uid 10090.")), false);
        check("a drop beats a gap", Occlusion.starting(List.of(nothing, "Dropping untrusted touch event due to com.overlay/10090")), false);
        check("a drop beats a sink", Occlusion.starting(List.of(sinking, "Dropping untrusted touch event due to com.overlay/10090")), false);

        check("nothing dropped", Occlusion.find(List.of("Dropping event because no targets were found: MotionEvent(...)"), at), null);
        check("bad uid", Occlusion.find(List.of("Dropping untrusted touch event due to x/abc"), at), null);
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
