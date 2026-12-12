package app.popcan.device;

import java.util.List;

final class Occlusion {
    static final String TAG = "InputDispatcher";
    private static final String STACK = "Stack of obscuring windows during untrusted touch";
    private static final String ENTRY = "* package=";
    private static final String DROP = "Dropping untrusted touch event due to ";
    private static final int MAX_NAME = 128;

    static final class Found {
        final int uid;
        final String pkg, window;

        Found(int uid, String pkg, String window) {
            this.uid = uid;
            this.pkg = pkg;
            this.window = window;
        }
    }

    private Occlusion() {}

    static Found parse(List<String> messages) {
        Found last = null;
        String window = null, owner = null;
        for (String m : messages) {
            String t = m.trim();
            if (t.startsWith(STACK)) {
                window = null;
                owner = null;
            } else if (t.startsWith(ENTRY)) {
                int comma = t.indexOf(", ");
                int open = t.indexOf("window={"), close = t.lastIndexOf("}, inputConfig={");
                if (comma > 0 && open > 0 && close > open) {
                    owner = t.substring(ENTRY.length(), comma);
                    window = t.substring(open + "window={".length(), close);
                }
            } else if (t.startsWith(DROP)) {
                String who = t.substring(DROP.length());
                int slash = who.lastIndexOf('/');
                if (slash < 0) continue;
                int uid;
                try {
                    uid = Integer.parseInt(who.substring(slash + 1));
                } catch (NumberFormatException e) {
                    continue;
                }
                last = new Found(uid, clean(who.substring(0, slash)), who.equals(owner) ? clean(window) : "");
                window = null;
                owner = null;
            }
        }
        return last;
    }

    static String clean(String s) {
        StringBuilder b = new StringBuilder();
        for (int i = 0; i < s.length() && b.length() < MAX_NAME; i++) {
            char c = s.charAt(i);
            b.append(Character.isISOControl(c) ? ' ' : c);
        }
        return b.toString();
    }

    static String describe(Found f, long settleMs) {
        String who = f.window.isEmpty() ? "a window" : "window \"" + f.window + "\"";
        String owner = f.pkg.isEmpty() ? "uid " + f.uid : f.pkg + " (uid " + f.uid + ")";
        return "Android dropped the touch as untrusted for " + settleMs + " ms: " + who + " of " + owner + " covers that point";
    }
}
