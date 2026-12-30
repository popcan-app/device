package com.android.server.pm;

import android.content.pm.PackageInstaller;
import android.util.Log;
import java.lang.reflect.Field;

public final class PopcanInstalls {
    static final int REQUEST_DOWNGRADE = 0x80, ALLOW_DOWNGRADE = 0x100000;

    private PopcanInstalls() {}

    static int allowed(int flags, boolean owner) {
        return owner && (flags & REQUEST_DOWNGRADE) != 0 ? flags | ALLOW_DOWNGRADE : flags;
    }

    public static void created(PackageInstaller.SessionParams params, int uid) {
        try {
            Field f = PackageInstaller.SessionParams.class.getField("installFlags");
            int flags = f.getInt(params);
            if ((flags & REQUEST_DOWNGRADE) == 0) return;
            f.setInt(params, allowed(flags, PopcanServices.owner(uid % SignatureOverride.PER_USER_RANGE)));
        } catch (ReflectiveOperationException | RuntimeException e) {
            Log.e("PopcanInstalls", "an older version stays refused", e);
        }
    }
}
