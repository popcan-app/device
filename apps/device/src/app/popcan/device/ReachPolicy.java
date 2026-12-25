package app.popcan.device;

import java.util.Collection;
import java.util.regex.Pattern;

final class ReachPolicy {
    static final String HIDDEN = "hidden", VISIBLE = "visible", OFF = "off";
    static final int MAX_PACKAGES = 500;
    private static final Pattern PACKAGE = Pattern.compile("[A-Za-z][A-Za-z0-9_]*(\\.[A-Za-z0-9_]+)*");

    static final class Decision {
        final boolean bridge;
        final String reason, pkg;

        Decision(boolean bridge, String reason, String pkg) {
            this.bridge = bridge;
            this.reason = reason;
            this.pkg = pkg;
        }

        @Override
        public boolean equals(Object o) {
            if (!(o instanceof Decision)) return false;
            Decision d = (Decision) o;
            return bridge == d.bridge && same(reason, d.reason) && same(pkg, d.pkg);
        }

        @Override
        public int hashCode() {
            return (bridge ? 1 : 0) + 31 * (reason == null ? 0 : reason.hashCode()) + 961 * (pkg == null ? 0 : pkg.hashCode());
        }

        private static boolean same(String a, String b) {
            return a == null ? b == null : a.equals(b);
        }
    }

    private ReachPolicy() {}

    static boolean mode(String m) {
        return HIDDEN.equals(m) || VISIBLE.equals(m) || OFF.equals(m);
    }

    static boolean validPackage(String s) {
        return s != null && s.length() <= 255 && PACKAGE.matcher(s).matches();
    }

    static String excluded(Collection<String> exclude, Collection<String> foreground) {
        for (String p : foreground) if (exclude.contains(p)) return p;
        return null;
    }

    static Decision decide(String mode, Collection<String> exclude, Collection<String> foreground) {
        if (!VISIBLE.equals(mode)) return new Decision(false, mode, null);
        String bank = excluded(exclude, foreground);
        return bank != null ? new Decision(false, "excluded", bank) : new Decision(true, null, null);
    }

    /** Whether a call needs the screen read, which Off refuses to everybody; agents get no pages of web views either. */
    static boolean readsScreen(String method, boolean agent, boolean ends) {
        if (method.equals("ui.global") || ends && (method.equals("ui.watch") || method.equals("ui.subscribe"))) return false;
        return method.startsWith("ui.") || agent && method.startsWith("web.");
    }

    static long idleMs(boolean pageRead, boolean excludedInFront) {
        return pageRead || excludedInFront ? 15_000 : 300_000;
    }
}
