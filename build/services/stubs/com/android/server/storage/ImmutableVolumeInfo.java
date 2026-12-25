package com.android.server.storage;

import android.os.storage.VolumeInfo;

public final class ImmutableVolumeInfo {
    public final VolumeInfo mVolumeInfo = null;

    public ImmutableVolumeInfo clone() {
        throw new RuntimeException("stub");
    }

    public String getId() {
        throw new RuntimeException("stub");
    }

    public int getMountUserId() {
        throw new RuntimeException("stub");
    }

    public int getType() {
        throw new RuntimeException("stub");
    }
}
