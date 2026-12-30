package android.print;

import android.content.ComponentName;
import android.graphics.drawable.Icon;
import android.os.Binder;
import android.os.IBinder;
import android.os.IInterface;
import android.os.ParcelFileDescriptor;
import android.os.RemoteException;
import java.util.List;

public interface IPrintSpooler extends IInterface {
    void removeObsoletePrintJobs();

    void getPrintJobInfos(IPrintSpoolerCallbacks callback, ComponentName componentName, int state, int appId, int sequence) throws RemoteException;

    void getPrintJobInfo(PrintJobId printJobId, IPrintSpoolerCallbacks callback, int appId, int sequence) throws RemoteException;

    void createPrintJob(PrintJobInfo printJob);

    void setPrintJobState(PrintJobId printJobId, int status, String stateReason, IPrintSpoolerCallbacks callback, int sequence) throws RemoteException;

    void setProgress(PrintJobId printJobId, float progress);

    void setStatus(PrintJobId printJobId, CharSequence status);

    void setStatusRes(PrintJobId printJobId, int status, CharSequence appPackageName);

    void onCustomPrinterIconLoaded(PrinterId printerId, Icon icon, IPrintSpoolerCallbacks callbacks, int sequence) throws RemoteException;

    void getCustomPrinterIcon(PrinterId printerId, IPrintSpoolerCallbacks callbacks, int sequence) throws RemoteException;

    void clearCustomPrinterIconCache(IPrintSpoolerCallbacks callbacks, int sequence) throws RemoteException;

    void setPrintJobTag(PrintJobId printJobId, String tag, IPrintSpoolerCallbacks callback, int sequence) throws RemoteException;

    void writePrintJobData(ParcelFileDescriptor fd, PrintJobId printJobId);

    void setClient(IPrintSpoolerClient client);

    void setPrintJobCancelling(PrintJobId printJobId, boolean cancelling);

    void pruneApprovedPrintServices(List<ComponentName> servicesToKeep);

    abstract class Stub extends Binder implements IPrintSpooler {
        @Override
        public IBinder asBinder() {
            throw new RuntimeException("Stub!");
        }
    }
}
