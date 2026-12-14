package com.android.server;

import android.content.Context;
import android.os.IBinder;

public abstract class SystemService {
    public SystemService(Context context) {
        throw new RuntimeException("stub");
    }

    public final Context getContext() {
        throw new RuntimeException("stub");
    }

    protected final void publishBinderService(String name, IBinder service) {
        throw new RuntimeException("stub");
    }

    public void onStart() {}
}
