package app.popcan.device;

import org.json.JSONObject;

final class Dexopt {
    private Dexopt() {}

    static JSONObject start(JSONObject p) throws Exception {
        return Web.forward("dexopt.start", new JSONObject()).put("started", true);
    }

    static JSONObject state(JSONObject p) throws Exception {
        return Web.forward("dexopt.state", new JSONObject());
    }

    static JSONObject cancel(JSONObject p) throws Exception {
        return Web.forward("dexopt.cancel", new JSONObject());
    }
}
