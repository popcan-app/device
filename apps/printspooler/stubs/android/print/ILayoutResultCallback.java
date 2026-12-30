package android.print;

import android.os.Binder;
import android.os.IBinder;
import android.os.ICancellationSignal;
import android.os.IInterface;

public interface ILayoutResultCallback extends IInterface {
    void onLayoutStarted(ICancellationSignal cancellation, int sequence);

    void onLayoutFinished(PrintDocumentInfo info, boolean changed, int sequence);

    void onLayoutFailed(CharSequence error, int sequence);

    void onLayoutCanceled(int sequence);

    abstract class Stub extends Binder implements ILayoutResultCallback {
        @Override
        public IBinder asBinder() {
            throw new RuntimeException("Stub!");
        }
    }
}
