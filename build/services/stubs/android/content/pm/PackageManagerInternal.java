package android.content.pm;

public abstract class PackageManagerInternal {
    public abstract com.android.server.pm.pkg.PackageStateInternal getPackageStateInternal(String packageName);

    public abstract int getPackageUid(String packageName, long flags, int userId);
}
