package com.android.server.pm;

import android.app.AppGlobals;
import android.content.pm.PackageManager;
import android.content.pm.PackageManagerInternal;
import android.os.Binder;
import android.os.SystemProperties;
import android.util.Log;
import android.util.SparseArray;
import com.android.internal.pm.parsing.pkg.ParsedPackage;
import com.android.internal.pm.pkg.component.ParsedActivity;
import com.android.internal.pm.pkg.component.ParsedActivityImpl;
import com.android.internal.pm.pkg.parsing.ParsingPackage;
import com.android.server.LocalServices;
import com.android.server.pm.pkg.PackageState;
import com.android.server.pm.pkg.PackageUserState;
import java.util.List;
import java.util.Set;

public final class PopcanServices {
    static final Set<String> MICROG = Set.of("com.google.android.gms", "com.android.vending");
    static final String STORE = "app.popcan.store";
    static final String BROWSER = "org.chromium.chrome";
    // The most Android allows; Chromium itself takes 20.
    static final int MAX_WINDOWS = 24;
    static final String RUNNING = "sys.popcan.services_jar";
    static final String BOOTED = "ro.popcan.services.";
    static final String LAST = "sys.popcan.services.";
    private static final String TAG = "PopcanServices";

    private PopcanServices() {}

    static boolean managed(String pkg) {
        return pkg != null && (MICROG.contains(pkg) || STORE.equals(pkg));
    }

    static String booted(String pkg) {
        return BOOTED + (MICROG.contains(pkg) ? "microg" : "store");
    }

    static boolean word(String booted, String last) {
        return "1".equals(last.isEmpty() ? booted : last);
    }

    static boolean blocked(String pkg, boolean component, boolean owner) {
        return !component && !owner && managed(pkg);
    }

    static boolean signs(String pkg, boolean system, int enabledState) {
        return MICROG.contains(pkg) && system && enabledState == PackageManager.COMPONENT_ENABLED_STATE_ENABLED;
    }

    static boolean signs(PackageState ps, int userId) {
        String pkg = ps.getPackageName();
        return MICROG.contains(pkg) && signs(pkg, ps.isSystem(), ps.getUserStateOrDefault(userId).getEnabledState());
    }

    public static void scanned(ParsedPackage pkg) {
        if (pkg == null) return;
        if (managed(pkg.getPackageName())) ((ParsingPackage) pkg).setEnabled(false);
        if (BROWSER.equals(pkg.getPackageName())) keepWindows(pkg.getActivities());
    }

    static void keepWindows(List<ParsedActivity> activities) {
        for (ParsedActivity a : activities) ((ParsedActivityImpl) a).setMaxRecents(MAX_WINDOWS);
    }

    public static void ready() {
        PackageManagerInternal pm = LocalServices.getService(PackageManagerInternal.class);
        for (String pkg : MICROG) settle(pm, pkg);
        settle(pm, STORE);
        SystemProperties.set(RUNNING, "1");
    }

    private static void settle(PackageManagerInternal pm, String pkg) {
        if (word(SystemProperties.get(booted(pkg), ""), SystemProperties.get(LAST + pkg, ""))) return;
        PackageState ps = pm.getPackageStateInternal(pkg);
        if (ps == null) return;
        SparseArray<? extends PackageUserState> users = ps.getUserStates();
        for (int i = 0; i < users.size(); i++) {
            if (users.valueAt(i).getEnabledState() != PackageManager.COMPONENT_ENABLED_STATE_ENABLED) continue;
            try {
                AppGlobals.getPackageManager().setApplicationEnabledSetting(pkg, PackageManager.COMPONENT_ENABLED_STATE_DISABLED, 0, users.keyAt(i), "android");
            } catch (Exception e) {
                Log.e(TAG, "can't switch " + pkg + " off for user " + users.keyAt(i), e);
            }
        }
    }

    public static boolean ignores(List<PackageManager.ComponentEnabledSetting> settings) {
        if (settings == null) return false;
        for (PackageManager.ComponentEnabledSetting s : settings) {
            if (s.getComponentName() != null) continue;
            String pkg = packageName(s);
            if (!managed(pkg)) continue;
            if (blocked(pkg, false, owner())) {
                Log.w(TAG, pkg + " is switched by services.configure only");
                return true;
            }
            SystemProperties.set(LAST + pkg, s.getEnabledState() == PackageManager.COMPONENT_ENABLED_STATE_ENABLED ? "1" : "0");
        }
        return false;
    }

    private static String packageName(PackageManager.ComponentEnabledSetting s) {
        try {
            return (String) PackageManager.ComponentEnabledSetting.class.getMethod("getPackageName").invoke(s);
        } catch (ReflectiveOperationException e) {
            throw new IllegalStateException(e);
        }
    }

    private static boolean owner() {
        int appId = Binder.getCallingUid() % SignatureOverride.PER_USER_RANGE;
        if (appId == android.os.Process.SYSTEM_UID) return Binder.getCallingPid() == android.os.Process.myPid();
        return owner(appId);
    }

    static boolean owner(int appId) {
        int uid = LocalServices.getService(PackageManagerInternal.class).getPackageUid(SignatureOverride.OWNER, 0, 0);
        return uid >= 0 && appId == uid % SignatureOverride.PER_USER_RANGE;
    }
}
