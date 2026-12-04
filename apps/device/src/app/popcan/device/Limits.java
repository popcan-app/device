package app.popcan.device;

import org.json.JSONArray;
import org.json.JSONObject;

final class Limits {
    static final int ITEMS = 500;
    static final int LIST = 50;
    static final int ID = 256;
    static final int TEXT = 16 * 1024;
    static final int PHOTO_BYTES = 1024 * 1024;
    static final int PAGE = 100;

    static JSONArray items(JSONObject p, String key) throws Server.Failure {
        JSONArray a = p.optJSONArray(key);
        if (a == null) throw new Server.Failure("bad_params", key + " must be an array");
        if (a.length() > ITEMS) throw new Server.Failure("bad_params", key + " holds more than " + ITEMS + " items");
        return a;
    }

    static JSONArray list(JSONObject o, String key) throws Server.Failure {
        if (!o.has(key)) return new JSONArray();
        JSONArray a = o.optJSONArray(key);
        if (a == null || a.length() > LIST) throw new Server.Failure("bad_params", key + " must be an array of at most " + LIST);
        return a;
    }

    static String id(JSONObject o, String key) throws Server.Failure {
        String s = o.optString(key, "");
        if (s.isEmpty() || s.length() > ID) throw new Server.Failure("bad_params", key + " must be 1 to " + ID + " characters");
        return s;
    }

    static String text(JSONObject o, String key) throws Server.Failure {
        Object v = o.opt(key);
        if (!(v instanceof String)) throw new Server.Failure("bad_params", key + " must be a string");
        String s = (String) v;
        if (s.length() > TEXT || s.indexOf('\0') >= 0) throw new Server.Failure("bad_params", key + " is too long or holds NUL");
        return s;
    }

    static int limit(JSONObject p) {
        int n = p.optInt("limit", PAGE);
        return Math.max(1, Math.min(ITEMS, n));
    }
}
