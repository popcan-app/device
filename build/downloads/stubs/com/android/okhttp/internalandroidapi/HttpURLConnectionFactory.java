package com.android.okhttp.internalandroidapi;

import java.io.IOException;
import java.net.URL;
import java.net.URLConnection;
import java.util.concurrent.TimeUnit;
import javax.net.SocketFactory;

public final class HttpURLConnectionFactory {
    public void setNewConnectionPool(int maxIdle, long keepAlive, TimeUnit unit) {
        throw new UnsupportedOperationException();
    }

    public void setDns(Dns dns) {
        throw new UnsupportedOperationException();
    }

    public URLConnection openConnection(URL url, SocketFactory sockets) throws IOException {
        throw new UnsupportedOperationException();
    }
}
