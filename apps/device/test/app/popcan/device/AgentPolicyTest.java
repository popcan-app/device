package app.popcan.device;

import java.util.List;
import java.util.Objects;
import java.util.Set;

public final class AgentPolicyTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (Objects.equals(got, want)) return;
        failures++;
        System.out.println(what + ": " + got + ", want " + want);
    }

    public static void main(String[] args) {
        for (String m : new String[] {"a11y.set", "ui.subscribe", "ui.views", "ime.text", "autofill.offer", "autofill.respond", "autofill.take", "passkey.respond",
                "browser.sessions.list", "browser.sessions.clear", "browser.sessions.remove"}) {
            check(m, AgentPolicy.ownerOnly(m), true);
        }
        for (String m : new String[] {"ui.tree", "a11y.state", "input.tap", "ime.commit", "ime.key", "autofill.fill"}) check(m, AgentPolicy.ownerOnly(m), false);
        for (String m : new String[] {"ui.tree", "ui.find", "ui.act", "ui.capture", "ui.views", "ui.later"}) check(m + " of the owner", AgentPolicy.readsForOwner(m), true);
        for (String m : new String[] {"ui.watch", "ui.subscribe", "ui.global", "display.screenshot", "input.tap", "web.text"}) {
            check(m + " of the owner", AgentPolicy.readsForOwner(m), false);
        }

        for (String m : new String[] {"ui.tree", "ui.find", "ui.act", "ui.wait", "ui.scrollTo", "ui.capture", "ui.global", "ui.later", "input.tap", "input.swipe",
                "input.touch", "input.key"}) {
            check(m + " without a display", AgentPolicy.display(m, null, null), AgentPolicy.ANYWHERE);
            check(m + " on one", AgentPolicy.display(m, 3, null), 3);
        }
        check("a screenshot", AgentPolicy.display("display.screenshot", null, 2), 2);
        check("a screenshot of nothing", AgentPolicy.display("display.screenshot", 2, null), AgentPolicy.ANYWHERE);
        check("text for a display", AgentPolicy.display("ime.commit", 4, null), 4);
        check("text for the editor", AgentPolicy.display("ime.commit", null, null), AgentPolicy.NOWHERE);
        check("a launch over it", AgentPolicy.display("display.launch", 0, null), AgentPolicy.NOWHERE);

        for (String m : new String[] {"ui.tree", "ui.find", "ui.wait", "ui.capture", "ui.scrollTo", "display.screenshot"}) check(m, AgentPolicy.reads(m), true);
        for (String m : new String[] {"ui.act", "ui.global", "input.tap", "display.launch"}) check(m, AgentPolicy.reads(m), false);

        List<AgentPolicy.Front> shown = List.of(new AgentPolicy.Front(0, 0, "com.example.a"), new AgentPolicy.Front(3, 0, "com.example.b"),
                new AgentPolicy.Front(4, 10, "com.example.a"), new AgentPolicy.Front(5, 0, "com.example.a"));
        check("typing into an app on two displays", AgentPolicy.typedOn(shown, List.of("com.example.a"), 0), Set.of(0, 5));
        check("typing into its clone", AgentPolicy.typedOn(shown, List.of("com.example.a"), 10), Set.of(4));
        check("typing into one of a shared uid", AgentPolicy.typedOn(shown, List.of("com.example.x", "com.example.b"), 0), Set.of(3));
        check("typing into an app without a task", AgentPolicy.typedOn(shown, List.of("com.example.b"), 10), Set.of(AgentPolicy.ANYWHERE));
        check("typing into nobody", AgentPolicy.typedOn(shown, List.of(), 0), Set.of(AgentPolicy.ANYWHERE));

        Set<String> unread = Set.of("com.example.bank");
        check("another app", AgentPolicy.refused(unread, List.of("com.example.bank2", "com.example")), null);
        check("one of two", AgentPolicy.refused(unread, List.of("com.example.a", "com.example.bank")), "com.example.bank");

        check("a key", AgentPolicy.ofKey("0|com.example.bank|7|tag|x|10090"), Set.of("com.example.bank"));
        check("no key", AgentPolicy.ofKey("com.example.bank"), Set.of());
        for (String p : new String[] {"/Android/media/com.example.bank", "Android/media/com.example.bank/a.jpg", "//Android//media//com.example.bank/x",
                "/android/MEDIA/com.example.bank/x", "/Android/./media/com.example.bank", "./Android/media/./com.example.bank/x"}) {
            check(p, AgentPolicy.inFolder("files.list", p, "com.example.bank"), true);
        }
        for (String p : new String[] {"/Download/Android/media/com.example.bank", "/Android/media/com.example.bank2", "/Android/media", "/"}) {
            check(p, AgentPolicy.inFolder("files.list", p, "com.example.bank"), false);
        }
        for (String m : new String[] {"files.move", "files.delete"}) {
            check(m + " of a folder around it", AgentPolicy.inFolder(m, "/Android/./media", "com.example.bank"), true);
            check(m + " beside it", AgentPolicy.inFolder(m, "/Android/media/com.example.a", "com.example.bank"), false);
        }

        check("the page", AgentPolicy.page("a/1", "b/2", "c"), "a/1");
        check("an empty page beside a target", AgentPolicy.page("", "b/2", "c"), "b/2");
        check("only a browser", AgentPolicy.page("", "", "c"), "c");

        check("a page of the browser", AgentPolicy.processOf("chrome_devtools_remote/AB12"), -1);
        check("a page in an app", AgentPolicy.processOf("webview_devtools_remote_4711/AB12"), 4711);
        check("its socket", AgentPolicy.processOf("webview_devtools_remote_4711"), 4711);
        check("a broken name is nobody's", AgentPolicy.processOf("webview_devtools_remote_x/1"), 0);
        if (failures > 0) System.exit(1);
        System.out.println("AgentPolicyTest ok");
    }
}
