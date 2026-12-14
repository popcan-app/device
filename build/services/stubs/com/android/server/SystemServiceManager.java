package com.android.server;

public class SystemServiceManager {
    public <T extends SystemService> T startService(Class<T> serviceClass) {
        throw new RuntimeException("stub");
    }
}
