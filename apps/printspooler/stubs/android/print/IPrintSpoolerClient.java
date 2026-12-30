package android.print;

import android.os.IInterface;
import android.os.RemoteException;

public interface IPrintSpoolerClient extends IInterface {
    void onAllPrintJobsHandled() throws RemoteException;

    void onPrintJobStateChanged(PrintJobInfo printJob) throws RemoteException;
}
