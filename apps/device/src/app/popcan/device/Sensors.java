package app.popcan.device;

import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.os.SystemClock;
import android.util.Log;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.LinkedHashMap;
import java.util.Map;
import org.json.JSONArray;
import org.json.JSONObject;

final class Sensors {
    private static final String SOCKET = "popcan.sensors";

    private static final class Sensor {
        boolean active;
        long periodUs;
        double[] values = new double[0];
    }

    private static final Map<String, Sensor> sensors = new LinkedHashMap<>();
    private static OutputStream out;

    private Sensors() {}

    static void start() {
        Thread t = new Thread(Sensors::loop, "popcan-sensors");
        t.setDaemon(true);
        t.start();
    }

    static JSONObject list() throws Exception {
        JSONArray a = new JSONArray();
        synchronized (sensors) {
            for (Map.Entry<String, Sensor> e : sensors.entrySet()) {
                JSONArray v = new JSONArray();
                for (double d : e.getValue().values) v.put(d);
                a.put(new JSONObject().put("sensor", e.getKey()).put("active", e.getValue().active)
                        .put("periodUs", e.getValue().periodUs).put("values", v));
            }
        }
        return new JSONObject().put("sensors", a);
    }

    static JSONObject set(JSONObject p) throws Exception {
        String name = Limits.text(p, "sensor");
        JSONArray v = p.optJSONArray("values");
        if (v == null || v.length() == 0 || v.length() > 3) throw new Server.Failure("bad_params", "values: 1 to 3 numbers");
        StringBuilder line = new StringBuilder("set ").append(name);
        for (int i = 0; i < v.length(); i++) {
            double d = v.optDouble(i, Double.NaN);
            if (Double.isNaN(d) || Double.isInfinite(d)) throw new Server.Failure("bad_params", "values must be numbers");
            line.append(' ').append((float) d);
        }
        synchronized (sensors) {
            if (!sensors.containsKey(name)) throw new Server.Failure("bad_params", "unknown sensor " + name);
            if (sensors.get(name).values.length != v.length()) {
                throw new Server.Failure("bad_params", name + " takes " + sensors.get(name).values.length + " values");
            }
            if (out == null) throw new Server.Failure("hal_unavailable", "the sensors HAL is not connected");
            try {
                out.write((line + "\n").getBytes(StandardCharsets.UTF_8));
                out.flush();
            } catch (IOException e) {
                throw new Server.Failure("hal_unavailable", e.toString());
            }
        }
        return new JSONObject();
    }

    private static void loop() {
        for (;;) {
            try (LocalSocket s = new LocalSocket()) {
                s.connect(new LocalSocketAddress(SOCKET));
                synchronized (sensors) {
                    out = s.getOutputStream();
                }
                BufferedReader in = new BufferedReader(new InputStreamReader(s.getInputStream(), StandardCharsets.UTF_8));
                String line;
                while ((line = in.readLine()) != null) handle(line);
            } catch (IOException e) {
                Log.d(App.TAG, "sensors HAL: " + e);
            } finally {
                synchronized (sensors) {
                    out = null;
                }
            }
            SystemClock.sleep(1000);
        }
    }

    private static void handle(String line) {
        String[] f = line.split(" ");
        if (f.length < 2) return;
        try {
            switch (f[0]) {
                case "active": {
                    boolean active = f[2].equals("1");
                    long period = Long.parseLong(f[3]);
                    boolean changed;
                    synchronized (sensors) {
                        Sensor s = sensors.computeIfAbsent(f[1], k -> new Sensor());
                        changed = s.active != active || (active && s.periodUs != period);
                        s.active = active;
                        s.periodUs = period;
                    }
                    if (changed) Server.emit("sensors.active", new JSONObject().put("sensor", f[1]).put("active", active).put("periodUs", period));
                    break;
                }
                case "value": {
                    double[] v = new double[f.length - 2];
                    for (int i = 0; i < v.length; i++) v[i] = Double.parseDouble(f[i + 2]);
                    synchronized (sensors) {
                        sensors.computeIfAbsent(f[1], k -> new Sensor()).values = v;
                    }
                    break;
                }
                case "error":
                    Log.w(App.TAG, "sensors HAL: " + line);
                    break;
                default:
                    break;
            }
        } catch (Exception e) {
            Log.w(App.TAG, "sensors line " + line + ": " + e);
        }
    }
}
