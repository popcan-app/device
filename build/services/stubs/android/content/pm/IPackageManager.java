package android.content.pm;

public interface IPackageManager {
    void setApplicationEnabledSetting(String packageName, int newState, int flags, int userId, String callingPackage) throws android.os.RemoteException;
}
