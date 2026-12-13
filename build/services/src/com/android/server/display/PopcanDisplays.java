package com.android.server.display;

import android.view.Display;

public final class PopcanDisplays {
    private PopcanDisplays() {}

    public static DisplayDeviceInfo keepOn(DisplayDeviceInfo info) {
        if (info != null && info.state != Display.STATE_ON) {
            info.state = Display.STATE_ON;
        }
        return info;
    }
}
