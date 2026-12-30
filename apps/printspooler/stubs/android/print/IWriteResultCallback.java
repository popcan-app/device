package android.print;

import android.os.Binder;
import android.os.IBinder;
import android.os.ICancellationSignal;
import android.os.IInterface;

public interface IWriteResultCallback extends IInterface {
    void onWriteStarted(ICancellationSignal cancellation, int sequence);

    void onWriteFinished(PageRange[] pages, int sequence);

    void onWriteFailed(CharSequence error, int sequence);

    void onWriteCanceled(int sequence);

    abstract class Stub extends Binder implements IWriteResultCallback {
        @Override
        public IBinder asBinder() {
            throw new RuntimeException("Stub!");
        }
    }
}
