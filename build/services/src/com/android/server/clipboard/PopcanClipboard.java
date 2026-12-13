package com.android.server.clipboard;

import android.content.pm.UserInfo;
import android.os.Binder;
import java.util.ArrayList;
import java.util.List;

public final class PopcanClipboard {
    private static final int PER_USER_RANGE = 100000;
    private static final int FIRST_APP_UID = 10000;
    private static final String DEVICE_PKG = "app.popcan.device";

    private PopcanClipboard() {}

    public static boolean allowCrossUser(String pkg, int uid) {
        if (!DEVICE_PKG.equals(pkg)) return false;
        int caller = Binder.getCallingUid();
        int appId = caller % PER_USER_RANGE;
        return caller / PER_USER_RANGE == 0
                && uid / PER_USER_RANGE > 0
                && appId >= FIRST_APP_UID
                && appId == uid % PER_USER_RANGE;
    }

    public static int intendingUser(int base, int passed) {
        if (passed > 0) return passed;
        int caller = Binder.getCallingUid() / PER_USER_RANGE;
        return caller > 0 ? caller : base;
    }

    public static List<?> relatedProfiles(List<?> base, int userId) {
        if (base == null || base.isEmpty()) return base;
        List<Object> own = new ArrayList<>(1);
        for (Object o : base) {
            if (o instanceof UserInfo && ((UserInfo) o).id == userId) {
                own.add(o);
            }
        }
        return own.isEmpty() ? base : own;
    }
}
