package com.android.providers.downloads;

import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.net.Network;
import android.net.TrafficStats;
import android.system.ErrnoException;
import android.system.Os;
import android.system.OsConstants;
import android.util.Log;
import com.android.okhttp.internalandroidapi.HttpURLConnectionFactory;
import java.io.ByteArrayOutputStream;
import java.io.FileDescriptor;
import java.io.IOException;
import java.io.InputStream;
import java.lang.reflect.Field;
import java.net.ConnectException;
import java.net.InetAddress;
import java.net.Socket;
import java.net.SocketAddress;
import java.net.URL;
import java.net.URLConnection;
import java.net.UnknownHostException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.TimeUnit;
import javax.net.SocketFactory;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/** Sends each download with sockets and lookups of the app that asked for it, which popcan-net hands out. */
public final class PopcanDownloads {
    private static final String HELPER = "popcan.fetch";
    private static final int TIMEOUT_MS = 45000;
    private static final int MAX_REPLY = 16384;
    /** Android gives a download up at five failures and adds one after each try. */
    private static final int PATIENT = 3;
    private static final int TCP_INFO = 11;
    private static final int TCP_CLOSE = 7;

    private PopcanDownloads() {}

    public static URLConnection open(Network network, URL url) throws IOException {
        int uid = TrafficStats.getThreadStatsUid();
        if (uid < 0) throw new IOException("a download of no app");
        HttpURLConnectionFactory f = new HttpURLConnectionFactory();
        f.setNewConnectionPool(0, 1, TimeUnit.SECONDS);
        f.setDns(host -> lookup(network, uid, host));
        return f.openConnection(url, new AppSockets(network, uid));
    }

    private static List<InetAddress> lookup(Network network, int uid, String host) throws UnknownHostException {
        try (LocalSocket helper = new LocalSocket()) {
            JSONArray in = ask(helper, new JSONObject().put("uid", uid).put("net", Long.parseLong(network.toString())).put("host", host))
                    .getJSONArray("addresses");
            List<InetAddress> out = new ArrayList<>();
            for (int i = 0; i < in.length(); i++) {
                out.add(InetAddress.getByAddress(host, android.net.InetAddresses.parseNumericAddress(in.getString(i)).getAddress()));
            }
            return out;
        } catch (IOException | JSONException | RuntimeException e) {
            UnknownHostException u = new UnknownHostException("Unable to resolve host \"" + host + "\": " + e.getMessage());
            u.initCause(e);
            throw u;
        }
    }

    private static JSONObject ask(LocalSocket helper, JSONObject what) throws IOException, JSONException {
        helper.connect(new LocalSocketAddress(HELPER));
        if (helper.getPeerCredentials().getUid() != 0) throw new IOException("@" + HELPER + " is not served by popcan-net");
        helper.setSoTimeout(TIMEOUT_MS);
        helper.getOutputStream().write((what + "\n").getBytes(StandardCharsets.UTF_8));
        InputStream in = helper.getInputStream();
        ByteArrayOutputStream line = new ByteArrayOutputStream();
        for (int b = in.read(); b != '\n'; b = in.read()) {
            if (b < 0 || line.size() == MAX_REPLY) throw new IOException("no answer from popcan-net");
            line.write(b);
        }
        JSONObject reply = new JSONObject(new String(line.toByteArray(), StandardCharsets.UTF_8));
        if (!reply.optBoolean("ok")) {
            if (reply.optBoolean("steered")) keepTrying();
            throw new IOException(reply.optString("error"));
        }
        return reply;
    }

    private static void keepTrying() {
        try {
            Thread download = Thread.currentThread();
            Field delta = download.getClass().getDeclaredField("mInfoDelta");
            delta.setAccessible(true);
            Object info = delta.get(download);
            Field failed = info.getClass().getDeclaredField("mNumFailed");
            failed.setAccessible(true);
            failed.setInt(info, Math.min(failed.getInt(info), PATIENT));
        } catch (ReflectiveOperationException | RuntimeException e) {
            Log.w("PopcanDownloads", "a refused download counts as failed", e);
        }
    }

    private static final class AppSocket extends Socket {
        private final LocalSocket helper = new LocalSocket();
        private boolean steered;

        AppSocket(Network network, int uid) throws IOException {
            FileDescriptor[] got = null;
            boolean done = false;
            try {
                getReuseAddress();
                steered = ask(helper, new JSONObject().put("uid", uid)).optBoolean("steered");
                got = helper.getAncillaryFileDescriptors();
                if (got == null || got.length != 1) throw new IOException("no socket from popcan-net");
                FileDescriptor own = (FileDescriptor) Socket.class.getMethod("getFileDescriptor$").invoke(this);
                Os.dup2(got[0], (Integer) FileDescriptor.class.getMethod("getInt$").invoke(own));
                network.bindSocket(this);
                done = true;
            } catch (ErrnoException | JSONException | ReflectiveOperationException e) {
                throw new IOException(e);
            } finally {
                for (int i = 0; got != null && i < got.length; i++) closeQuietly(got[i]);
                if (!done) close();
            }
        }

        private static void closeQuietly(FileDescriptor fd) {
            try {
                Os.close(fd);
            } catch (ErrnoException ignored) {
            }
        }

        /** A connection nobody took is closed before anybody can ask its state. */
        @Override
        public void connect(SocketAddress to, int timeout) throws IOException {
            try {
                super.connect(to, timeout);
            } catch (ConnectException e) {
                if (steered) keepTrying();
                throw e;
            }
        }

        /** Whether the other end cut the connection: what the app's route refuses ends so. */
        private boolean refused() {
            try {
                Object fd = Socket.class.getMethod("getFileDescriptor$").invoke(this);
                int info = (Integer) Os.class.getMethod("getsockoptInt", FileDescriptor.class, int.class, int.class)
                        .invoke(null, fd, OsConstants.IPPROTO_TCP, TCP_INFO);
                return (info & 0xff) == TCP_CLOSE;
            } catch (ReflectiveOperationException | RuntimeException e) {
                return false;
            }
        }

        @Override
        public synchronized void close() throws IOException {
            if (steered && !isClosed() && refused()) keepTrying();
            try {
                super.close();
            } finally {
                helper.close();
            }
        }
    }

    private static final class AppSockets extends SocketFactory {
        private final Network network;
        private final int uid;

        AppSockets(Network network, int uid) {
            this.network = network;
            this.uid = uid;
        }

        @Override
        public Socket createSocket() throws IOException {
            return new AppSocket(network, uid);
        }

        @Override
        public Socket createSocket(String host, int port) {
            throw new UnsupportedOperationException();
        }

        @Override
        public Socket createSocket(String host, int port, InetAddress local, int localPort) {
            throw new UnsupportedOperationException();
        }

        @Override
        public Socket createSocket(InetAddress host, int port) {
            throw new UnsupportedOperationException();
        }

        @Override
        public Socket createSocket(InetAddress host, int port, InetAddress local, int localPort) {
            throw new UnsupportedOperationException();
        }
    }
}
