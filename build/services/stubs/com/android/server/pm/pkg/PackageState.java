package com.android.server.pm.pkg;

public interface PackageState {
    AndroidPackage getAndroidPackage();

    String getPackageName();

    PackageUserState getUserStateOrDefault(int userId);

    android.util.SparseArray<? extends PackageUserState> getUserStates();

    boolean isSystem();
}
