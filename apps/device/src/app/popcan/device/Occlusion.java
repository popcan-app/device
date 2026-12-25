package app.popcan.device;

import java.util.ArrayList;
import java.util.List;

final class Occlusion {
    static final String TAG = "InputDispatcher";
    private static final String STACK = "Stack of obscuring windows during untrusted touch";
    private static final String ENTRY = "* package=";
    private static final String DROP = "Dropping untrusted touch event due to ", OCCLUDED = "Untrusted touch due to occlusion";
    private static final String UNCONNECTED = "Not sending touch to ", NO_CONNECTION = " because there's no corresponding connection";
    private static final String MISDIRECTED = "Dropping injected touch event: ", SINKING = "Not sending touch gesture to ", SINK = " ActivityRecordInputSink ", SYSTEM = " owned by uid 1000.", NOTHING = "Dropping injected touch event: No valid window target ";
    private static final int MAX_NAME = 128;
    private static final float NEAR = 1.5f;

    static final class Found {
        final int uid;
        final String pkg, window;
        final float x, y;

        Found(int uid, String pkg, String window, float x, float y) {
            this.uid = uid;
            this.pkg = pkg;
            this.window = window;
            this.x = x;
            this.y = y;
        }

        boolean near(Pointers.P[] at) {
            for (Pointers.P p : at) if (Math.abs(p.x - x) <= NEAR && Math.abs(p.y - y) <= NEAR) return true;
            return false;
        }

        boolean same(Found o) {
            return uid == o.uid && pkg.equals(o.pkg) && window.equals(o.window);
        }
    }

    private Occlusion() {}

    static Found find(List<String> messages, Pointers.P[] at) {
        List<Found> drops = parse(messages);
        for (int i = drops.size() - 1; i >= 0; i--) if (drops.get(i).near(at)) return drops.get(i);
        if (drops.isEmpty()) return null;
        Found last = drops.get(drops.size() - 1);
        for (Found f : drops) if (!f.same(last)) return null;
        return last;
    }

    static boolean gone(List<String> messages) {
        boolean unconnected = false;
        for (String m : messages) {
            String t = m.trim();
            if (t.startsWith(DROP) || t.startsWith(STACK) || t.startsWith(OCCLUDED)) return false;
            if (t.startsWith(UNCONNECTED) && t.endsWith(NO_CONNECTION)) unconnected = true;
        }
        return unconnected;
    }

    static boolean starting(List<String> messages) {
        boolean sink = false;
        for (String m : messages) {
            String t = m.trim();
            if (t.startsWith(DROP) || t.startsWith(STACK) || t.startsWith(OCCLUDED)) return false;
            if (t.startsWith(NOTHING)) sink = true;
            else if (t.startsWith(MISDIRECTED)) sink = t.contains(SINK) && t.endsWith(SYSTEM);
            else if (t.startsWith(SINKING) || t.startsWith(UNCONNECTED)) sink = t.contains(SINK);
        }
        return sink;
    }

    static List<Found> parse(List<String> messages) {
        List<Found> drops = new ArrayList<>();
        String window = null, owner = null;
        float x = Float.NaN, y = Float.NaN;
        for (String m : messages) {
            String t = m.trim();
            if (t.startsWith(STACK)) {
                window = null;
                owner = null;
                x = Float.NaN;
                y = Float.NaN;
                int open = t.indexOf('('), comma = t.indexOf(", ", open), close = t.indexOf(')', open);
                if (open > 0 && comma > open && close > comma) {
                    try {
                        x = Float.parseFloat(t.substring(open + 1, comma));
                        y = Float.parseFloat(t.substring(comma + 2, close));
                    } catch (NumberFormatException e) {
                        x = Float.NaN;
                        y = Float.NaN;
                    }
                }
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
                int uid = -1;
                if (slash >= 0) {
                    try {
                        uid = Integer.parseInt(who.substring(slash + 1));
                    } catch (NumberFormatException e) {
                        uid = -1;
                    }
                }
                if (uid >= 0) drops.add(new Found(uid, clean(who.substring(0, slash)), who.equals(owner) ? clean(window) : "", x, y));
                window = null;
                owner = null;
                x = Float.NaN;
                y = Float.NaN;
            }
        }
        return drops;
    }

    static String clean(String s) {
        StringBuilder b = new StringBuilder();
        for (int i = 0; i < s.length() && b.length() < MAX_NAME; i++) {
            char c = s.charAt(i);
            b.append(Character.isISOControl(c) ? ' ' : c);
        }
        return b.toString();
    }

    static String describe(Found f) {
        String who = f.window.isEmpty() ? "a window" : "window \"" + f.window + "\"";
        String owner = f.pkg.isEmpty() ? "uid " + f.uid : f.pkg + " (uid " + f.uid + ")";
        return "Android dropped the touch as untrusted: " + who + " of " + owner + " covers that point";
    }
}
