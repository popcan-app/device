package com.android.printspooler;

import android.content.ComponentName;
import android.content.Context;
import android.graphics.drawable.Icon;
import android.os.ParcelFileDescriptor;
import android.os.RemoteException;
import android.print.IPrintSpooler;
import android.print.IPrintSpoolerCallbacks;
import android.print.IPrintSpoolerClient;
import android.print.PrintJobId;
import android.print.PrintJobInfo;
import android.print.PrinterId;
import java.io.IOException;
import java.util.List;

/** Answers Android's print service. There are no printers, so what is about them is answered with nothing. */
public final class Spooler extends IPrintSpooler.Stub {
    private final Context context;

    public Spooler(Context context) {
        this.context = context;
    }

    @Override
    public void setClient(IPrintSpoolerClient client) {
        Jobs.client(context, client);
    }

    @Override
    public void getPrintJobInfos(IPrintSpoolerCallbacks callback, ComponentName service, int state, int appId, int sequence) throws RemoteException {
        callback.onGetPrintJobInfosResult(Jobs.of(appId), sequence);
    }

    @Override
    public void getPrintJobInfo(PrintJobId id, IPrintSpoolerCallbacks callback, int appId, int sequence) throws RemoteException {
        callback.onGetPrintJobInfoResult(Jobs.one(id, appId), sequence);
    }

    @Override
    public void setPrintJobCancelling(PrintJobId id, boolean cancelling) {
        if (cancelling) Jobs.cancel(id);
    }

    @Override
    public void setPrintJobState(PrintJobId id, int state, String reason, IPrintSpoolerCallbacks callback, int sequence) throws RemoteException {
        callback.onSetPrintJobStateResult(false, sequence);
    }

    @Override
    public void setPrintJobTag(PrintJobId id, String tag, IPrintSpoolerCallbacks callback, int sequence) throws RemoteException {
        callback.onSetPrintJobTagResult(false, sequence);
    }

    @Override
    public void onCustomPrinterIconLoaded(PrinterId id, Icon icon, IPrintSpoolerCallbacks callbacks, int sequence) throws RemoteException {
        callbacks.onCustomPrinterIconCached(sequence);
    }

    @Override
    public void getCustomPrinterIcon(PrinterId id, IPrintSpoolerCallbacks callbacks, int sequence) throws RemoteException {
        callbacks.onGetCustomPrinterIconResult(null, sequence);
    }

    @Override
    public void clearCustomPrinterIconCache(IPrintSpoolerCallbacks callbacks, int sequence) throws RemoteException {
        callbacks.customPrinterIconCacheCleared(sequence);
    }

    @Override
    public void writePrintJobData(ParcelFileDescriptor fd, PrintJobId id) {
        try {
            fd.close();
        } catch (IOException ignored) {
        }
    }

    @Override
    public void createPrintJob(PrintJobInfo job) {}

    @Override
    public void removeObsoletePrintJobs() {}

    @Override
    public void setProgress(PrintJobId id, float progress) {}

    @Override
    public void setStatus(PrintJobId id, CharSequence status) {}

    @Override
    public void setStatusRes(PrintJobId id, int status, CharSequence app) {}

    @Override
    public void pruneApprovedPrintServices(List<ComponentName> keep) {}
}
