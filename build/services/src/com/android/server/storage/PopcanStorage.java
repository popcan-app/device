package com.android.server.storage;

import android.os.Binder;
import android.util.Log;

public final class PopcanStorage {
    private PopcanStorage() {}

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
