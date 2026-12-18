package app.popcan.device;

import org.json.JSONObject;

final class Autofill {
    static JSONObject offer(JSONObject p) throws Exception {
        if (p.optString("requestId").isEmpty()) throw new Server.Failure("bad_params", "requestId");
        return new JSONObject();
    }

    static JSONObject respond(JSONObject p) throws Exception {
        if (p.optString("requestId").isEmpty()) throw new Server.Failure("bad_params", "requestId");
        return new JSONObject().put("answered", true);
    }

    static JSONObject fill(JSONObject p) throws Exception {
        if (p.optString("entryId").isEmpty()) throw new Server.Failure("bad_params", "entryId");
        return new JSONObject().put("filled", false);
    }
}
