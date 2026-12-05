package app.popcan.probe;

import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.util.Log;
import java.io.InputStream;
import java.net.ConnectException;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.PortUnreachableException;
import java.net.Socket;
import java.net.SocketTimeoutException;
import java.nio.charset.StandardCharsets;

final class Net {
    private static final String TAG = "PopcanProbe";
    private static final int TIMEOUT = 3000;

    private Net() {}

    static void run(String id, String targets) {
        new Thread(() -> {
            for (String t : targets.split(",")) {
                t = t.trim();
                if (t.isEmpty()) continue;
                Log.i(TAG, "PROBE net " + id + " " + t + " " + check(t));
            }
            Log.i(TAG, "PROBE net " + id + " done");
        }).start();
    }

    static String check(String target) {
        int colon = target.indexOf(':');
        if (colon < 0) return "error:target";
        String kind = target.substring(0, colon), rest = target.substring(colon + 1);
        try {
            switch (kind) {
                case "tcp":
                    return tcp(host(rest), port(rest));
                case "udp":
                    return udp(host(rest), port(rest));
                case "unix":
                    return unix(rest);
                case "dns":
                    return dns(rest);
                default:
                    return "error:kind";
            }
        } catch (Exception e) {
            return "error:" + e.getClass().getSimpleName();
        }
    }

    private static String host(String hp) {
        String h = hp.substring(0, hp.lastIndexOf(':'));
        return h.startsWith("[") ? h.substring(1, h.length() - 1) : h;
    }

    private static int port(String hp) {
        return Integer.parseInt(hp.substring(hp.lastIndexOf(':') + 1));
    }

    private static String tcp(String host, int port) throws Exception {
        try (Socket s = new Socket()) {
            s.connect(new InetSocketAddress(InetAddress.getByName(host), port), TIMEOUT);
            s.setSoTimeout(TIMEOUT);
            s.getOutputStream().write("probe\n".getBytes(StandardCharsets.UTF_8));
            return "ok:" + read(s.getInputStream());
        } catch (ConnectException e) {
            return "refused";
        } catch (SocketTimeoutException e) {
            return "timeout";
        } catch (java.net.SocketException e) {
            return "reset";
        }
    }

    private static String udp(String host, int port) throws Exception {
        try (DatagramSocket s = new DatagramSocket()) {
            s.setSoTimeout(TIMEOUT);
            s.connect(new InetSocketAddress(InetAddress.getByName(host), port));
            byte[] out = "probe".getBytes(StandardCharsets.UTF_8);
            s.send(new DatagramPacket(out, out.length));
            byte[] in = new byte[256];
            DatagramPacket p = new DatagramPacket(in, in.length);
            s.receive(p);
            return "ok:" + clean(new String(in, 0, p.getLength(), StandardCharsets.UTF_8));
        } catch (PortUnreachableException e) {
            return "refused";
        } catch (SocketTimeoutException e) {
            return "timeout";
        }
    }

    private static String dns(String name) {
        try {
            StringBuilder b = new StringBuilder();
            for (InetAddress a : InetAddress.getAllByName(name)) {
                if (b.length() > 0) b.append('+');
                b.append(a.getHostAddress());
            }
            return "ok:" + clean(b.toString());
        } catch (java.net.UnknownHostException e) {
            return "unresolved";
        }
    }

    private static String unix(String name) throws Exception {
        try (LocalSocket s = new LocalSocket()) {
            s.connect(new LocalSocketAddress(name, LocalSocketAddress.Namespace.ABSTRACT));
            s.setSoTimeout(TIMEOUT);
            try {
                s.getOutputStream().write("{\"id\":1,\"method\":\"ping\"}\n".getBytes(StandardCharsets.UTF_8));
                String r = read(s.getInputStream());
                return r == null ? "closed" : "ok:" + r;
            } catch (SocketTimeoutException e) {
                return "open";
            } catch (java.io.IOException e) {
                return "closed";
            }
        } catch (java.io.IOException e) {
            return "refused";
        }
    }

    private static String read(InputStream in) throws java.io.IOException {
        byte[] b = new byte[64];
        int n = in.read(b);
        return n < 0 ? null : clean(new String(b, 0, n, StandardCharsets.UTF_8));
    }

    private static String clean(String s) {
        return s.trim().replaceAll("[^A-Za-z0-9._:-]", "_");
    }
}
