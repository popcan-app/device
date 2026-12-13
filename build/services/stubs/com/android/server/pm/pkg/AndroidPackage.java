package com.android.server.pm.pkg;

public interface AndroidPackage {
    android.os.Bundle getMetaData();

    java.util.Set<String> getRequestedPermissions();
}
