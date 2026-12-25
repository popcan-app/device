package com.android.server.storage;

import android.content.pm.UserInfo;
import android.os.Binder;
import android.os.IVold;
import android.os.ServiceManager;
import android.util.Log;
import com.android.server.LocalServices;
import com.android.server.pm.UserManagerInternal;

public final class PopcanStorage {
    private PopcanStorage() {}

    public static void unlocking(int userId) {
        if (userId == 0) return;
        long token = Binder.clearCallingIdentity();
        try {
            UserInfo user = LocalServices.getService(UserManagerInternal.class).getUserInfo(userId);
            if (user == null || !user.isCloneProfile()) return;
            IVold.Stub.asInterface(ServiceManager.getService("vold")).onUserAdded(userId, user.serialNumber, user.profileGroupId);
        } catch (Exception e) {
            Log.w("PopcanStorage", "vold doesn't know whose storage profile " + userId + " shares: " + e);
        } finally {
            Binder.restoreCallingIdentity(token);
        }
    }

    public static void endSession(StorageUserConnection connection, String sessionId) {
        long token = Binder.clearCallingIdentity();
        try {
            connection.removeSessionAndWait(sessionId);
        } catch (Exception e) {
            Log.w("PopcanStorage", "session " + sessionId + " did not end: " + e);
        } finally {
            Binder.restoreCallingIdentity(token);
        }
    }
}
