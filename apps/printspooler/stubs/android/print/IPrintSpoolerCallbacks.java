package android.print;

import android.graphics.drawable.Icon;
import android.os.IInterface;
import android.os.RemoteException;
import java.util.List;

public interface IPrintSpoolerCallbacks extends IInterface {
    void onGetPrintJobInfosResult(List<PrintJobInfo> printJob, int sequence) throws RemoteException;

    void onSetPrintJobStateResult(boolean success, int sequence) throws RemoteException;

    void onSetPrintJobTagResult(boolean success, int sequence) throws RemoteException;

    void onGetPrintJobInfoResult(PrintJobInfo printJob, int sequence) throws RemoteException;

    void onGetCustomPrinterIconResult(Icon icon, int sequence) throws RemoteException;

    void onCustomPrinterIconCached(int sequence) throws RemoteException;

    void customPrinterIconCacheCleared(int sequence) throws RemoteException;
}
