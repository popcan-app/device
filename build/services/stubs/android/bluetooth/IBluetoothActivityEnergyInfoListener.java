package android.bluetooth;

import android.os.IInterface;
import android.os.RemoteException;

public interface IBluetoothActivityEnergyInfoListener extends IInterface {
    void onBluetoothActivityEnergyInfoAvailable(BluetoothActivityEnergyInfo info) throws RemoteException;
}
