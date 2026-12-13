package com.android.server.location;

import android.location.Location;
import android.os.Binder;
import android.os.SystemClock;
import android.provider.DeviceConfig;

public final class PopcanLocation {
    private static final int PER_USER_RANGE = 100000;
    private static final int FIRST_APP_UID = 10000;

    private PopcanLocation() {}

    public static Location forCaller(Location base, String provider) {
        int uid = Binder.getCallingUid();
        if (uid % PER_USER_RANGE < FIRST_APP_UID) return base;
        String table;
        long token = Binder.clearCallingIdentity();
        try {
            table = DeviceConfig.getProperty("popcan", "locations");
        } catch (Throwable t) {
            return base;
        } finally {
            Binder.restoreCallingIdentity(token);
        }
        if (table == null || table.isEmpty()) return base;
        String target = Integer.toString(uid) + " ";
        for (String line : table.split("\n")) {
            if (!line.startsWith(target)) continue;
            String[] f = line.split(" ");
            if (f.length < 7) continue;
            try {
                String p = provider != null ? provider : (base != null ? base.getProvider() : "gps");
                Location l = new Location(p);
                l.setLatitude(Double.parseDouble(f[1]));
                l.setLongitude(Double.parseDouble(f[2]));
                l.setAccuracy(Float.parseFloat(f[3]));
                if (!"NaN".equals(f[4])) l.setAltitude(Double.parseDouble(f[4]));
                if (!"NaN".equals(f[5])) l.setSpeed(Float.parseFloat(f[5]));
                if (!"NaN".equals(f[6])) l.setBearing(Float.parseFloat(f[6]));
                l.setTime(System.currentTimeMillis());
                l.setElapsedRealtimeNanos(SystemClock.elapsedRealtimeNanos());
                return l;
            } catch (NumberFormatException ignored) {
                return base;
            }
        }
        return base;
    }
}
