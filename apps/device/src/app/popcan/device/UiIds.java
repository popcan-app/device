package app.popcan.device;

import java.nio.charset.StandardCharsets;
import java.util.Set;

final class UiIds {
    static final long UNDEFINED = 0x7fffffff7fffffffL;

    private UiIds() {}

    static String source(int windowId, long sourceNodeId) {
        if (sourceNodeId == UNDEFINED || sourceNodeId == -1) return null;
        return "w" + windowId + ":" + Long.toHexString(sourceNodeId);
    }

    static String sibling(String className, String viewId) {
        return (className == null ? "" : className) + "|" + (viewId == null ? "" : viewId);
    }

    static String fallback(int windowId, String parent, String sibling, int ordinal) {
        long h = 0xcbf29ce484222325L;
        for (byte b : ((parent == null ? "" : parent) + "\n" + sibling + "\n" + ordinal).getBytes(StandardCharsets.UTF_8)) {
            h ^= b & 0xff;
            h *= 0x100000001b3L;
        }
        return "w" + windowId + ":h" + Long.toHexString(h);
    }

    static String unique(String id, Set<String> seen) {
        String out = id;
        for (int n = 2; !seen.add(out); n++) out = id + "~" + n;
        return out;
    }

    static int window(String id) {
        if (id == null || !id.startsWith("w")) return -1;
        int colon = id.indexOf(':');
        if (colon < 2 || colon == id.length() - 1) return -1;
        try {
            return Integer.parseInt(id.substring(1, colon));
        } catch (NumberFormatException e) {
            return -1;
        }
    }
}
