package app.popcan.device;

import android.app.Service;
import android.content.Intent;
import android.os.Binder;
import android.os.IBinder;
import android.os.Parcel;
import android.os.RemoteException;

public class QuickstepService extends Service {
    private static final int ON_OVERVIEW_TOGGLE = IBinder.FIRST_CALL_TRANSACTION + 6;
    private static final int ON_OVERVIEW_SHOWN = IBinder.FIRST_CALL_TRANSACTION + 7;
    private static final int ON_OVERVIEW_HIDDEN = IBinder.FIRST_CALL_TRANSACTION + 8;
    private static final int ON_UNBIND = IBinder.FIRST_CALL_TRANSACTION + 35;

    private static final String DESCRIPTOR = "com.android.systemui.shared.recents.ILauncherProxy";

    private static void reply(IBinder callback) throws RemoteException {
        if (callback == null) return;
        Parcel p = Parcel.obtain();
        try {
            p.writeInterfaceToken("android.os.IRemoteCallback");
            p.writeInt(0);
            callback.transact(IBinder.FIRST_CALL_TRANSACTION, p, null, IBinder.FLAG_ONEWAY);
        } finally {
            p.recycle();
        }
    }

    private final Binder proxy = new Binder() {
        @Override
        protected boolean onTransact(int code, Parcel data, Parcel reply, int flags) throws RemoteException {
            if (code == INTERFACE_TRANSACTION) {
                if (reply != null) reply.writeString(DESCRIPTOR);
                return true;
            }
            switch (code) {
                case ON_OVERVIEW_TOGGLE:
                    RecentsActivity.toggle(QuickstepService.this, false);
                    break;
                case ON_OVERVIEW_SHOWN:
                    RecentsActivity.toggle(QuickstepService.this, true);
                    break;
                case ON_OVERVIEW_HIDDEN:
                    RecentsActivity.dismiss();
                    break;
                case ON_UNBIND:
                    data.enforceInterface(DESCRIPTOR);
                    reply(data.readStrongBinder());
                    break;
                default:
                    break;
            }
            if (reply != null) reply.writeNoException();
            return true;
        }
    };

    @Override
    public IBinder onBind(Intent intent) {
        return proxy;
    }
}
