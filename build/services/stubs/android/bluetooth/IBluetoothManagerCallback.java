package android.bluetooth;

import android.os.IBinder;
import android.os.IInterface;
import android.os.RemoteException;

public interface IBluetoothManagerCallback extends IInterface {
    void onBluetoothServiceUp(IBinder bluetoothService) throws RemoteException;
}
