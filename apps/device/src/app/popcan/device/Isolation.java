package app.popcan.device;

import org.json.JSONArray;
import org.json.JSONObject;

final class Isolation {
    static final int MAX_PORTS = 64;
    static final int MAX_SUBNETS = 32;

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
        JSONObject req = new JSONObject().put("ports", ports);
        if (p.has("subnets")) {
            JSONArray n = p.optJSONArray("subnets");
            if (n == null || n.length() > MAX_SUBNETS) throw new Server.Failure("bad_params", "subnets must be an array of at most " + MAX_SUBNETS);
            JSONArray subnets = new JSONArray();
            for (int i = 0; i < n.length(); i++) {
                Object v = n.get(i);
                if (!(v instanceof String) || ((String) v).length() > 64) throw new Server.Failure("bad_params", "subnets are CIDR prefixes");
                subnets.put(v);
            }
            req.put("subnets", subnets);
        }
        return Network.request("guard.set", req);
    }
}
