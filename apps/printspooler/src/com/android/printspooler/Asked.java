package com.android.printspooler;

import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.net.Uri;
import android.os.Bundle;
import android.util.Log;

/** A page in a browser prints by itself when it wants to, so its job needs somebody who touched the display before. */
final class Asked {
    private static final Uri TOUCHES = Uri.parse("content://0@app.popcan.device.prints");

    private Asked() {}

    static boolean browser(Context c, String app) {
        Intent any = new Intent(Intent.ACTION_VIEW, Uri.parse("http://popcan.invalid/")).addCategory(Intent.CATEGORY_BROWSABLE);
        for (ResolveInfo r : c.getPackageManager().queryIntentActivities(any, PackageManager.MATCH_ALL)) {
            if (r.activityInfo.packageName.equals(app)) return true;
        }
        return false;
    }

    static boolean paid(Context c, int display) {
        Bundle in = new Bundle();
        in.putInt("display", display);
        try {
            Bundle out = c.getContentResolver().call(TOUCHES, "pay", null, in);
            return out != null && out.getBoolean("paid");
        } catch (RuntimeException e) {
            Log.w(Jobs.TAG, "whether the page was touched is not known: " + e);
            return false;
        }
    }
}
