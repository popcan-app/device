package android.print;

import android.os.Binder;
import android.os.IBinder;
import android.os.IInterface;

public interface IPrintDocumentAdapterObserver extends IInterface {
    void onDestroy();

    abstract class Stub extends Binder implements IPrintDocumentAdapterObserver {
        @Override
        public IBinder asBinder() {
            throw new RuntimeException("Stub!");
        }
    }
}
