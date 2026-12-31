package app.popcan.device;

import java.util.ArrayList;
import java.util.Collection;
import java.util.Collections;
import java.util.List;
import java.util.Set;
import java.util.TreeSet;

final class AgentPolicy {
    static final int NOWHERE = -2, ANYWHERE = -1;
    private static final Set<String> OWNER = Set.of("a11y.set", "ui.subscribe", "ui.views", "ime.text", "autofill.offer", "autofill.respond", "autofill.take", "passkey.respond",
            "browser.sessions.list", "browser.sessions.clear", "browser.sessions.remove");
    private static final Set<String> ACTS = Set.of("ui.act", "ui.global");

    private AgentPolicy() {}

    /** Methods that give more than an agent may have and that no agent needs. */
    static boolean ownerOnly(String method) {
        return OWNER.contains(method);
    }

    /** The display a call is about; without one that is every display. */
    static int display(String method, Integer display, Integer id) {
        if (method.equals("display.screenshot")) return id == null ? ANYWHERE : id;
        if (method.startsWith("ui.") || method.startsWith("input.")) return display == null ? ANYWHERE : display;
        if (method.startsWith("ime.") && display != null) return display;
        return NOWHERE;
    }

    /** Whether the answer shows a screen, so that what came to the front meanwhile matters. */
    static boolean reads(String method) {
        return method.equals("display.screenshot") || method.startsWith("ui.") && !ACTS.contains(method);
    }

    /** Whether the owner's own call reads an app too, which "do not read this app" refuses as well; pictures stay. */
    static boolean readsForOwner(String method) {
        return method.startsWith("ui.") && !Set.of("ui.watch", "ui.subscribe", "ui.global").contains(method);
    }

    static final class Front {
        final int display, user;
        final String pkg;

        Front(int display, int user, String pkg) {
            this.display = display;
            this.user = user;
            this.pkg = pkg;
        }
    }

    /** The displays where the app that has the keyboard shows; every display when that is not known. */
    static Set<Integer> typedOn(Collection<Front> shown, Collection<String> packages, int user) {
        Set<Integer> out = new TreeSet<>();
        for (Front f : shown) if (f.user == user && packages.contains(f.pkg)) out.add(f.display);
        return out.isEmpty() ? Collections.singleton(ANYWHERE) : out;
    }

    static String refused(Collection<String> unread, Collection<String> packages) {
        for (String p : packages) if (unread.contains(p)) return p;
        return null;
    }

    /** The app a notification's key names: user|package|id|tag|uid. */
    static Collection<String> ofKey(String key) {
        String[] parts = key.split("\\|", 3);
        return parts.length == 3 ? Collections.singleton(parts[1]) : Collections.emptySet();
    }

    /** Whose folder on the shared storage a call reaches by a path; those under data and obb are closed to everybody. */
    static boolean inFolder(String method, String path, String pkg) {
        List<String> parts = new ArrayList<>();
        for (String s : path.split("/")) if (!s.isEmpty() && !s.equals(".")) parts.add(s);
        String[] folder = {"Android", "media", pkg};
        for (int i = 0; i < Math.min(parts.size(), folder.length); i++) if (!parts.get(i).equalsIgnoreCase(folder[i])) return false;
        return parts.size() >= folder.length || method.equals("files.move") || method.equals("files.delete");
    }

    /** The page a web call is about, chosen as popcan-web chooses it. */
    static String page(String page, String target, String browser) {
        return !page.isEmpty() ? page : !target.isEmpty() ? target : browser;
    }

    /** The process a page belongs to by its name (browser socket/target), or -1 for the browser. */
    static int processOf(String page) {
        String socket = page.contains("/") ? page.substring(0, page.indexOf('/')) : page;
        if (!socket.startsWith("webview_devtools_remote_")) return -1;
        try {
            return Integer.parseInt(socket.substring("webview_devtools_remote_".length()));
        } catch (NumberFormatException e) {
            return 0;
        }
    }
}
