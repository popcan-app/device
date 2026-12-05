package app.popcan.device;

import org.json.JSONArray;
import org.json.JSONObject;

final class Isolation {
    static final int MAX_PORTS = 64;

    private Isolation() {}

    static JSONObject state(JSONObject p) throws Exception {
        return Network.request("guard", new JSONObject());
    }

    static JSONObject set(JSONObject p) throws Exception {
        JSONArray a = p.optJSONArray("ports");
        if (a == null || a.length() > MAX_PORTS) throw new Server.Failure("bad_params", "ports must be an array of at most " + MAX_PORTS);
        JSONArray ports = new JSONArray();
        for (int i = 0; i < a.length(); i++) {
            Object v = a.get(i);
            if (!(v instanceof Integer) || (Integer) v < 1 || (Integer) v > 65535) throw new Server.Failure("bad_params", "ports are 1 to 65535");
            ports.put(v);
        }
        return Network.request("guard.set", new JSONObject().put("ports", ports));
    }
}
