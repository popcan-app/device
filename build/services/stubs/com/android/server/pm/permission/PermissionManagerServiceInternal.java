package com.android.server.pm.permission;

public interface PermissionManagerServiceInternal {
    int checkPermission(String packageName, String permissionName, String persistentDeviceId, int userId);
}
