package android.bluetooth.le;

import android.os.IInterface;
import android.os.RemoteException;

public interface IScannerCallback extends IInterface {
    void onScannerRegistered(int status, int scannerId) throws RemoteException;
    void onScanResult(ScanResult scanResult) throws RemoteException;
}
