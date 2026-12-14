package com.android.server.pm;

public final class PopcanProfiles {
    private static final int MAX_CLONES = 999;

    private PopcanProfiles() {}

    public static UserTypeDetails.Builder cloneBuilder(UserTypeDetails.Builder builder) {
        if (builder == null) return null;
        return builder.setMaxAllowed(MAX_CLONES).setMaxAllowedPerParent(MAX_CLONES);
    }
}
