package com.android.server.pm.pkg;

public interface AndroidPackage {
    android.os.Bundle getMetaData();

    String getPackageName();

    java.util.Set<String> getRequestedPermissions();
}
