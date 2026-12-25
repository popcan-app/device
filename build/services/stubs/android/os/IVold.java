package android.os;

public interface IVold {
    void onUserAdded(int userId, int userSerial, int sharesStorageWithUserId) throws RemoteException;

    abstract class Stub {
        public static IVold asInterface(IBinder b) {
            throw new RuntimeException("stub");
        }
    }
}
