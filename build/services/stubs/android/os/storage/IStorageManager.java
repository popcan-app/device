package android.os.storage;

import android.os.IBinder;
import android.os.RemoteException;

public interface IStorageManager {
    VolumeInfo[] getVolumes(int flags) throws RemoteException;

    void mount(String volId) throws RemoteException;

    abstract class Stub {
        public static IStorageManager asInterface(IBinder b) {
            throw new RuntimeException("stub");
        }
    }
}
