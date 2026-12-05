package app.popcan.device;

import android.content.Context;
import android.content.pm.PackageManager;
import android.net.LocalSocket;
import android.util.Log;
import java.io.BufferedInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import org.json.JSONArray;
import org.json.JSONObject;

final class Logs {
    static final String SOCKET = "popcan.logs";
    private static App app;

    private Logs() {}

    static void start(App a) {
        app = a;
        Ops.serve(SOCKET, 4, Logs::session);
    }

    private static JSONObject request(Context c, JSONObject p, boolean follow) throws Exception {
        JSONObject r = new JSONObject().put("op", "logs").put("follow", follow);
        JSONArray uids = new JSONArray();
        if (p.has("package")) {
            String pkg = Limits.id(p, "package");
            try {
                uids.put(c.getPackageManager().getPackageUid(pkg, 0));
            } catch (PackageManager.NameNotFoundException e) {
                throw new Server.Failure("not_found", pkg + " is not installed");
            }
        }
        if (p.has("uid")) uids.put(p.optInt("uid", -1));
        if (uids.length() > 0) r.put("uids", uids);
        if (p.has("tag")) r.put("tags", new JSONArray().put(Limits.text(p, "tag")));
        if (p.has("tags")) r.put("tags", Limits.list(p, "tags"));
        if (p.has("buffers")) r.put("buffers", Limits.list(p, "buffers"));
        for (String k : new String[] {"pid", "max", "tail"}) if (p.has(k)) r.put(k, p.optInt(k, -1));
        if (p.has("since")) r.put("since", p.optLong("since", -1));
        if (p.has("level")) r.put("level", Limits.text(p, "level"));
        return r;
    }

    static JSONObject read(Context c, JSONObject p) throws Exception {
        return DataHelper.call(request(c, p, false), 20000);
    }

    private static void session(LocalSocket s) {
        OutputStream out = null;
        try {
            s.setSoTimeout(30000);
            InputStream in = new BufferedInputStream(s.getInputStream());
            out = s.getOutputStream();
            JSONObject h;
            try {
                h = new JSONObject(Camera.line(in));
            } catch (org.json.JSONException e) {
                throw new Server.Failure("bad_params", "the header is not a JSON object");
            }
            try (DataHelper d = DataHelper.open(request(app, h, true), 0)) {
                Ops.reply(out, new JSONObject().put("ok", true));
                s.setSoTimeout(0);
                Thread watch = new Thread(() -> {
                    try {
                        while (in.read() >= 0) {}
                    } catch (IOException ignored) {
                    }
                    d.close();
                }, "popcan-logs-watch");
                watch.setDaemon(true);
                watch.start();
                byte[] buf = new byte[1 << 16];
                for (int n; (n = d.in.read(buf)) > 0;) {
                    out.write(buf, 0, n);
                    out.flush();
                }
            }
        } catch (Server.Failure f) {
            if (out != null) {
                try {
                    Ops.reply(out, Ops.refusal(f.code, f.getMessage()));
                } catch (IOException ignored) {
                }
            }
        } catch (Exception e) {
            Log.d(App.TAG, "logs: " + e);
        }
    }
}
