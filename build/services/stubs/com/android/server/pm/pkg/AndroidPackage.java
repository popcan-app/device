package com.android.server.pm.pkg;

public interface AndroidPackage {
    java.util.List<com.android.internal.pm.pkg.component.ParsedActivity> getActivities();

    android.os.Bundle getMetaData();

    String getPackageName();

    java.util.Set<String> getRequestedPermissions();
}
