package android.print;

import android.os.Binder;
import android.os.Bundle;
import android.os.IBinder;
import android.os.IInterface;
import android.os.ParcelFileDescriptor;
import android.os.RemoteException;

public interface IPrintDocumentAdapter extends IInterface {
    void setObserver(IPrintDocumentAdapterObserver observer) throws RemoteException;

    void start() throws RemoteException;

    void layout(PrintAttributes oldAttributes, PrintAttributes newAttributes, ILayoutResultCallback callback, Bundle metadata, int sequence)
            throws RemoteException;

    void write(PageRange[] pages, ParcelFileDescriptor fd, IWriteResultCallback callback, int sequence) throws RemoteException;

    void finish() throws RemoteException;

    abstract class Stub extends Binder implements IPrintDocumentAdapter {
        public static IPrintDocumentAdapter asInterface(IBinder b) {
            throw new RuntimeException("Stub!");
        }
    }
}
