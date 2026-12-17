package com.android.server.pm;

import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.pm.PackageManagerInternal;
import android.content.pm.Signature;
import android.content.pm.SigningInfo;
import android.os.Binder;
import android.os.Bundle;
import android.os.SystemProperties;
import android.util.Log;
import com.android.server.LocalServices;
import com.android.server.pm.permission.PermissionManagerServiceInternal;
import com.android.server.pm.pkg.AndroidPackage;
import com.android.server.pm.pkg.PackageState;
import java.io.ByteArrayInputStream;
import java.security.cert.CertificateFactory;
import java.security.cert.X509Certificate;
import java.util.List;
import java.util.Set;

public final class SignatureOverride {
    static final String PERMISSION = "android.permission.FAKE_PACKAGE_SIGNATURE";
    static final String META = "fake-signature";
    static final String DEFAULT_DEVICE = "default:0";
    static final String OWNER = "app.popcan.device";
    static final int PER_USER_RANGE = 100000;
    static final boolean ON = SystemProperties.getBoolean("ro.popcan.signatures", false);
    private static volatile int ownerAppId = -1;

    private SignatureOverride() {}

    public static PackageInfo apply(PackageInfo pi, PackageState ps, int userId) {
        if (pi == null || ps == null || (pi.signatures == null && pi.signingInfo == null)) return pi;
        try {
            if (!PopcanServices.signs(ps, ON, userId)) return pi;
            AndroidPackage pkg = ps.getAndroidPackage();
            if (pkg == null) return pi;
            Bundle meta = pkg.getMetaData();
            if (meta == null) return pi;
            Object value = meta.get(META);
            if (!(value instanceof String)) return pi;
            Set<String> requested = pkg.getRequestedPermissions();
            if (requested == null || !requested.contains(PERMISSION)) return pi;
            PermissionManagerServiceInternal perms = LocalServices.getService(PermissionManagerServiceInternal.class);
            if (perms == null || perms.checkPermission(ps.getPackageName(), PERMISSION, DEFAULT_DEVICE, userId)
                    != PackageManager.PERMISSION_GRANTED) return pi;
            if (fromOwner(userId)) return pi;
            Signature sig = new Signature((String) value);
            X509Certificate cert = (X509Certificate) CertificateFactory.getInstance("X.509").generateCertificate(new ByteArrayInputStream(sig.toByteArray()));
            if (pi.signatures != null) pi.signatures = new Signature[] {sig};
            if (pi.signingInfo != null) pi.signingInfo = new SigningInfo(SigningInfo.VERSION_SIGNING_BLOCK_V3, List.of(sig), List.of(cert.getPublicKey()), null);
        } catch (Throwable t) {
            Log.w("SignatureOverride", "ignored for " + ps.getPackageName() + ": " + t);
        }
        return pi;
    }

    private static boolean fromOwner(int userId) {
        try {
            int id = ownerAppId;
            if (id < 0) {
                PackageManagerInternal pm = LocalServices.getService(PackageManagerInternal.class);
                int uid = pm == null ? -1 : pm.getPackageUid(OWNER, 0, userId);
                if (uid < 0) return false;
                ownerAppId = id = uid % PER_USER_RANGE;
            }
            return Binder.getCallingUid() % PER_USER_RANGE == id;
        } catch (Throwable t) {
            return false;
        }
    }
}
