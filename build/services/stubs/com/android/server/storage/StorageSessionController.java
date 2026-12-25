package com.android.server.storage;

import android.content.ComponentName;

public final class StorageSessionController {
    public ComponentName getExternalStorageServiceComponentName() {
        throw new RuntimeException("stub");
    }

    public StorageUserConnection onVolumeRemove(ImmutableVolumeInfo vol) {
        throw new RuntimeException("stub");
    }

    public void notifyVolumeStateChangedBase(ImmutableVolumeInfo vol) throws Exception {}
}
