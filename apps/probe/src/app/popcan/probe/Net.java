package app.popcan.probe;

import android.app.DownloadManager;
import android.content.Context;
import android.database.Cursor;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.os.SystemClock;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.system.StructTimeval;
import android.util.Log;
import java.io.FileDescriptor;
import java.io.IOException;
import java.io.InputStream;
import java.net.ConnectException;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.PortUnreachableException;
import java.net.ServerSocket;
import java.net.Socket;
import java.net.SocketTimeoutException;
import java.nio.charset.StandardCharsets;

final class Net {
    private static final String TAG = "PopcanProbe";
    private static final int TIMEOUT = 3000;
    private static final int DOWNLOAD_TIMEOUT = 20000;
    private static final int PATIENT_TIMEOUT = 180000;

    private Net() {}

    static void run(Context c, String id, String targets) {
        new Thread(() -> {
            for (String t : targets.split(",")) {
                t = t.trim();
                if (t.isEmpty()) continue;
                Log.i(TAG, "PROBE net " + id + " " + t + " " + (t.startsWith("download:") ? download(c, t.substring(9), DOWNLOAD_TIMEOUT)
                        : t.startsWith("patient:") ? download(c, t.substring(8), PATIENT_TIMEOUT) : check(t)));
            }
            Log.i(TAG, "PROBE net " + id + " done");
        }).start();
    }

    private static String download(Context c, String url, int timeout) {
        DownloadManager m = c.getSystemService(DownloadManager.class);
        long id = m.enqueue(new DownloadManager.Request(Uri.parse(url)));
        try {
            long end = SystemClock.elapsedRealtime() + timeout;
            while (SystemClock.elapsedRealtime() < end) {
                try (Cursor q = m.query(new DownloadManager.Query().setFilterById(id))) {
                    if (!q.moveToFirst()) return "error:gone";
                    int status = q.getInt(q.getColumnIndexOrThrow(DownloadManager.COLUMN_STATUS));
                    if (status == DownloadManager.STATUS_FAILED) return "failed:" + q.getInt(q.getColumnIndexOrThrow(DownloadManager.COLUMN_REASON));
                    if (status == DownloadManager.STATUS_SUCCESSFUL) {
                        try (InputStream in = new ParcelFileDescriptor.AutoCloseInputStream(m.openDownloadedFile(id))) {
                            return "ok:" + read(in);
                        }
                    }
                }
                SystemClock.sleep(200);
            }
            return "waiting";
        } catch (Exception e) {
            return "error:" + e.getClass().getSimpleName();
        } finally {
            m.remove(id);
        }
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
                case "ping":
                    return ping(rest);
                case "spray":
                    return spray(host(rest), port(rest));
                case "keep":
                    return keep(host(rest), port(rest));
                case "bind-tcp":
                    return bindTcp(Integer.parseInt(rest), false);
                case "serve-tcp":
                    return bindTcp(Integer.parseInt(rest), true);
                case "bind-udp":
                    return bindUdp(Integer.parseInt(rest));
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

    private static String ping(String host) throws Exception {
        InetAddress a = InetAddress.getByName(host);
        boolean six = a instanceof java.net.Inet6Address;
        FileDescriptor fd = Os.socket(six ? OsConstants.AF_INET6 : OsConstants.AF_INET, OsConstants.SOCK_DGRAM,
                six ? OsConstants.IPPROTO_ICMPV6 : OsConstants.IPPROTO_ICMP);
        try {
            Os.setsockoptTimeval(fd, OsConstants.SOL_SOCKET, OsConstants.SO_RCVTIMEO, StructTimeval.fromMillis(TIMEOUT));
            byte[] echo = {(byte) (six ? 128 : 8), 0, 0, 0, 0, 0, 0, 1, 'p', 'r', 'o', 'b', 'e'};
            Os.sendto(fd, echo, 0, echo.length, 0, a, 0);
            return "ok:" + Os.read(fd, new byte[256], 0, 256);
        } catch (ErrnoException e) {
            return e.errno == OsConstants.EAGAIN ? "timeout" : "refused";
        } finally {
            Os.close(fd);
        }
    }

    private static String spray(String host, int port) throws Exception {
        InetSocketAddress to = new InetSocketAddress(InetAddress.getByName(host), port);
        byte[] out = "spray".getBytes(StandardCharsets.UTF_8);
        long end = SystemClock.elapsedRealtime() + TIMEOUT;
        int failed = 0;
        while (SystemClock.elapsedRealtime() < end) {
            try (DatagramSocket s = new DatagramSocket()) {
                s.send(new DatagramPacket(out, out.length, to));
            } catch (IOException e) {
                failed++;
            }
            Thread.sleep(5);
        }
        return "ok:" + failed;
    }

    private static String keep(String host, int port) throws Exception {
        try (Socket s = new Socket()) {
            s.connect(new InetSocketAddress(InetAddress.getByName(host), port), TIMEOUT);
            long end = SystemClock.elapsedRealtime() + 15000;
            while (SystemClock.elapsedRealtime() < end) {
                s.getOutputStream().write("tick\n".getBytes(StandardCharsets.UTF_8));
                Thread.sleep(100);
            }
            return "ok:alive";
        } catch (IOException e) {
            return "reset";
        }
    }

    private static String bindTcp(int port, boolean serve) throws Exception {
        try (ServerSocket l = new ServerSocket()) {
            l.setReuseAddress(true);
            l.bind(new InetSocketAddress(port));
            if (!serve) return "bound";
            l.setSoTimeout(15000);
            try (Socket s = l.accept()) {
                s.setSoTimeout(TIMEOUT);
                return "got:" + read(s.getInputStream());
            }
        } catch (SocketTimeoutException e) {
            return "bound";
        } catch (IOException e) {
            return "denied";
        }
    }

    private static String bindUdp(int port) throws Exception {
        try (DatagramSocket s = new DatagramSocket(null)) {
            s.setReuseAddress(true);
            s.bind(new InetSocketAddress(port));
            return "bound";
        } catch (IOException e) {
            return "denied";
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
