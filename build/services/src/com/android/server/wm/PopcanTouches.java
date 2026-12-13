package com.android.server.wm;

import android.util.Log;
import android.view.SurfaceControl;

public final class PopcanTouches {
    private PopcanTouches() {}

    public static SurfaceControl trusted(SurfaceControl dim) {
        if (dim == null) return null;
        try (SurfaceControl.Transaction t = new SurfaceControl.Transaction()) {
            SurfaceControl.Transaction.class.getMethod("setTrustedOverlay", SurfaceControl.class, boolean.class).invoke(t, dim, true);
            t.apply();
        } catch (Throwable e) {
            Log.w("PopcanTouches", "dim layer stays untrusted: " + e);
        }
        return dim;
    }
}
