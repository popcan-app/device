package app.popcan.device;

import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import java.io.BufferedInputStream;
import java.io.ByteArrayOutputStream;
import java.io.Closeable;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.Set;
import org.json.JSONException;
import org.json.JSONObject;

final class DataHelper implements Closeable {
    private static final String SOCKET = "popcan.data";
    static final int MAX_LINE = 24 << 20;
    private static final Set<String> CODES = Set.of("bad_params", "not_found", "rejected", "timeout", "invalid", "unsupported", "busy");

    final LocalSocket socket;
    final InputStream in;
    final OutputStream out;
    final JSONObject reply;

    private DataHelper(LocalSocket socket, InputStream in, OutputStream out, JSONObject reply) {
        this.socket = socket;
        this.in = in;
        this.out = out;
        this.reply = reply;
    }

    static DataHelper open(JSONObject req, int timeoutMs) throws Server.Failure {
        LocalSocket s = new LocalSocket();
        try {
            s.connect(new LocalSocketAddress(SOCKET));
            s.setSoTimeout(timeoutMs);
            InputStream in = new BufferedInputStream(s.getInputStream(), 1 << 16);
            OutputStream out = s.getOutputStream();
            out.write((req + "\n").getBytes(StandardCharsets.UTF_8));
            out.flush();
            JSONObject rep = new JSONObject(line(in, MAX_LINE));
            check(rep);
            return new DataHelper(s, in, out, rep);
        } catch (IOException e) {
            close(s);
            throw new Server.Failure("helper_unavailable", "popcan-data: " + e.getMessage());
        } catch (JSONException e) {
            close(s);
            throw new Server.Failure("internal", "popcan-data reply: " + e.getMessage());
        } catch (Server.Failure f) {
            close(s);
            throw f;
        }
    }

    static JSONObject call(JSONObject req, int timeoutMs) throws Server.Failure {
        try (DataHelper h = open(req, timeoutMs)) {
            JSONObject r = h.reply;
            r.remove("ok");
            return r;
        }
    }

    JSONObject next() throws Server.Failure {
        try {
            JSONObject rep = new JSONObject(line(in, MAX_LINE));
            check(rep);
            rep.remove("ok");
            return rep;
        } catch (IOException e) {
            throw new Server.Failure("helper_unavailable", "popcan-data: " + e.getMessage());
        } catch (JSONException e) {
            throw new Server.Failure("internal", "popcan-data reply: " + e.getMessage());
        }
    }

    private static void check(JSONObject rep) throws Server.Failure {
        if (rep.optBoolean("ok", false)) return;
        JSONObject err = rep.optJSONObject("error");
        String code = err != null ? err.optString("code", "internal") : "internal";
        throw new Server.Failure(CODES.contains(code) ? code : "internal", err != null ? err.optString("message") : "popcan-data failed");
    }

    static String line(InputStream in, int max) throws IOException {
        ByteArrayOutputStream b = new ByteArrayOutputStream();
        for (int c; (c = in.read()) != '\n';) {
            if (c < 0) throw new IOException("closed before a line");
            if (b.size() >= max) throw new IOException("line too long");
            b.write(c);
        }
        return b.toString(StandardCharsets.UTF_8.name());
    }

    private static void close(LocalSocket s) {
        try {
            s.close();
        } catch (IOException ignored) {
        }
    }

    @Override
    public void close() {
        close(socket);
    }
}
