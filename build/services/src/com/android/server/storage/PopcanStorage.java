package com.android.server.storage;

import android.app.AppGlobals;
import android.app.job.IJobScheduler;
import android.app.job.JobInfo;
import android.content.ContentProviderClient;
import android.content.pm.PackageManagerInternal;
import android.content.pm.UserInfo;
import android.net.LocalSocket;
import android.net.LocalSocketAddress;
import android.os.Binder;
import android.os.IVold;
import android.os.Process;
import android.os.ServiceManager;
import android.os.SystemClock;
import android.os.storage.IStorageManager;
import android.os.storage.VolumeInfo;
import android.util.Log;
import com.android.server.LocalServices;
import com.android.server.pm.UserManagerInternal;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

public final class PopcanStorage {
    static final int EMULATED = 2, MOUNTED = 2, EJECTING = 5, UNMOUNTABLE = 6;
    static final int RETRIES = 5;
    private static final String TAG = "PopcanStorage";
    private static final String SCANNER = "com.android.providers.media.MediaService";
    private static final long QUIET_MS = 5000, DETACH_MS = 200, LOOK_MS = 20;
    private static final int RELEASE_MS = 6000;
    private static final long STOP_MS = QUIET_MS + RELEASE_MS;

    private static final Set<Integer> stopping = new HashSet<>();
    private static final Set<Integer> telling = new HashSet<>();
    private static final Map<Integer, Integer> tries = new HashMap<>();
    private static final Map<Integer, ImmutableVolumeInfo> mounted = new HashMap<>();
    private static StorageSessionController controller;

    private PopcanStorage() {}

    private static UserInfo clone(int userId) {
        if (userId == 0) return null;
        UserInfo user = LocalServices.getService(UserManagerInternal.class).getUserInfo(userId);
        return user != null && user.isCloneProfile() ? user : null;
    }

    public static void unlocking(int userId) {
        if (userId == 0) return;
        synchronized (stopping) {
            stopping.remove(userId);
            tries.remove(userId);
        }
        long token = Binder.clearCallingIdentity();
        try {
            UserInfo user = clone(userId);
            if (user == null) return;
            IVold.Stub.asInterface(ServiceManager.getService("vold")).onUserAdded(userId, user.serialNumber, user.profileGroupId);
        } catch (Exception e) {
            Log.w(TAG, "vold doesn't know whose storage profile " + userId + " shares: " + e);
        } finally {
            Binder.restoreCallingIdentity(token);
        }
    }

    public static void endSession(StorageUserConnection connection, String sessionId) {
        long token = Binder.clearCallingIdentity();
        try {
            connection.removeSessionAndWait(sessionId);
        } catch (Exception e) {
            Log.w(TAG, "session " + sessionId + " did not end: " + e);
        } finally {
            Binder.restoreCallingIdentity(token);
        }
    }

    public static void stateChanged(StorageSessionController c, ImmutableVolumeInfo vol) throws Exception {
        int user = vol.getMountUserId(), state = vol.mVolumeInfo.state;
        if (vol.getType() != EMULATED || clone(user) == null) {
            c.notifyVolumeStateChangedBase(vol);
            return;
        }
        synchronized (stopping) {
            controller = c;
            if (state == MOUNTED) {
                if (stopping.contains(user)) return;
                mounted.put(user, vol);
                tries.remove(user);
            }
            telling.add(user);
        }
        try {
            c.notifyVolumeStateChangedBase(vol);
        } finally {
            synchronized (stopping) {
                telling.remove(user);
                stopping.notifyAll();
            }
            if (state == UNMOUNTABLE) mountAgain(c, vol, user);
        }
    }

    private static boolean stops(int user) {
        synchronized (stopping) {
            return stopping.contains(user);
        }
    }

    static long pause(int tried) {
        return tried < RETRIES ? 300L << tried : -1;
    }

    private static void mountAgain(StorageSessionController c, ImmutableVolumeInfo vol, int user) {
        long wait;
        synchronized (stopping) {
            if (stopping.contains(user)) return;
            int tried = tries.getOrDefault(user, 0);
            wait = pause(tried);
            tries.put(user, tried + 1);
        }
        if (wait < 0) {
            Log.e(TAG, "the storage of profile " + user + " does not mount");
            return;
        }
        new Thread(() -> {
            SystemClock.sleep(wait);
            if (stops(user)) return;
            try {
                IStorageManager storage = IStorageManager.Stub.asInterface(ServiceManager.getService("mount"));
                boolean failed = false;
                for (VolumeInfo v : storage.getVolumes(0)) failed |= v.id.equals(vol.getId()) && v.state == UNMOUNTABLE;
                if (!failed) return;
                Log.i(TAG, "mounting the storage of profile " + user + " again");
                c.onVolumeRemove(vol);
                storage.mount(vol.getId());
            } catch (Exception e) {
                Log.w(TAG, vol.getId() + " can't be mounted again: " + e);
            }
        }, TAG).start();
    }

    public static void stopping(int user) {
        long token = Binder.clearCallingIdentity();
        try {
            if (clone(user) == null) return;
            synchronized (stopping) {
                stopping.add(user);
            }
            Thread t = new Thread(() -> {
                try {
                    quiet(user);
                } catch (Exception | LinkageError e) {
                    Log.e(TAG, "the storage service may still use the files of profile " + user, e);
                }
            }, TAG);
            t.start();
            t.join(STOP_MS);
            if (t.isAlive()) Log.w(TAG, "the storage service does not answer, profile " + user + " stops without it");
        } catch (Exception | LinkageError e) {
            Log.e(TAG, "the storage service may still use the files of profile " + user, e);
        } finally {
            Binder.restoreCallingIdentity(token);
        }
    }

    private static void quiet(int user) throws Exception {
        long start = SystemClock.uptimeMillis(), end = start + QUIET_MS, detached = 0;
        StorageSessionController c;
        ImmutableVolumeInfo vol;
        synchronized (stopping) {
            for (long left; telling.contains(user) && (left = end - SystemClock.uptimeMillis()) > 0;) stopping.wait(left);
            c = controller;
            vol = mounted.remove(user);
        }
        if (c == null || vol == null) return;
        ImmutableVolumeInfo ejecting = vol.clone();
        ejecting.mVolumeInfo.state = EJECTING;
        int uid = LocalServices.getService(PackageManagerInternal.class)
                .getPackageUid(c.getExternalStorageServiceComponentName().getPackageName(), 0, 0);
        for (boolean scans = true; scans;) {
            long now = SystemClock.uptimeMillis();
            if (now >= end) {
                Log.w(TAG, "the storage service still scans, profile " + user + " doesn't wait for it");
                break;
            }
            if (!stops(user)) return;
            if (now - detached >= DETACH_MS) {
                c.notifyVolumeStateChangedBase(ejecting);
                detached = now;
            }
            scans = scans(uid);
            if (scans) SystemClock.sleep(LOOK_MS);
        }
        if (stops(user)) settle(user, end - SystemClock.uptimeMillis());
        if (stops(user)) release(user, uid);
    }

    private static void settle(int user, long limit) throws InterruptedException {
        Thread t = new Thread(() -> {
            try (ContentProviderClient media = AppGlobals.getInitialApplication().getContentResolver().acquireUnstableContentProviderClient("media")) {
                if (media != null) media.call("wait_for_idle", null, null);
            } catch (Exception | LinkageError e) {
                Log.w(TAG, "the storage service doesn't say when it is done with the files of profile " + user + ": " + e);
            }
        }, TAG);
        t.start();
        t.join(Math.max(limit, 1));
        if (t.isAlive()) Log.w(TAG, "the storage service still works on new files, profile " + user + " doesn't wait for it");
    }

    private static void release(int user, int uid) throws IOException {
        try (LocalSocket s = new LocalSocket()) {
            s.connect(new LocalSocketAddress("popcan.storage"));
            s.setSoTimeout(RELEASE_MS);
            s.getOutputStream().write((user + " " + uid + "\n").getBytes(StandardCharsets.US_ASCII));
            if (s.getInputStream().read() != 'f') throw new IOException("popcan-storage could not free them");
        }
    }

    private static boolean scans(int uid) throws Exception {
        long token = Binder.clearCallingIdentity();
        try {
            Binder.restoreCallingIdentity((long) uid << 32 | Process.myPid());
            List<JobInfo> jobs = IJobScheduler.Stub.asInterface(ServiceManager.getService("jobscheduler")).getAllPendingJobsInNamespace(null).getList();
            for (JobInfo job : jobs) if (SCANNER.equals(job.getService().getClassName())) return true;
            return false;
        } finally {
            Binder.restoreCallingIdentity(token);
        }
    }
}
