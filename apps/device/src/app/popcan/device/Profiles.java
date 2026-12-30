package app.popcan.device;

import android.app.ActivityManager;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.os.Handler;
import android.os.HandlerThread;
import android.os.SystemClock;
import android.os.UserHandle;
import android.os.UserManager;
import android.os.storage.StorageManager;
import android.util.Log;
import java.lang.reflect.InvocationTargetException;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import org.json.JSONArray;
import org.json.JSONObject;

final class Profiles {
    static final String TYPE_CLONE = "android.os.usertype.profile.CLONE";
    private static final String PREFS = "profiles";
    private static final int DEFAULT_MAX_CLONES = 256;
    private static final int DEFAULT_IDLE_TIMEOUT_SEC = 300;
    private static final int MIN_IDLE_TIMEOUT_SEC = 10;
    private static final int MAX_IDLE_TIMEOUT_SEC = 86400;
    private static final long REAP_INTERVAL_MS = 15000;
    private static final int INSTALL_SUCCEEDED = 1;
    private static final int MAX_NAME = 64;
    private static final long START_TIMEOUT_MS = 15000;
    private static final long STOP_TIMEOUT_MS = 5000;
    private static final long GONE_POLL_MS = 200;
    private static final long GONE_TIMEOUT_MS = 120000;
    private static final long STORAGE_TIMEOUT_MS = 10000;
    private static final int VOLUME_EMULATED = 2;
    private static final int VOLUME_MOUNTED = 2;

    private static Context appCtx;
    private static Handler handler;
    private static Thread mcsThread;
    private static final long MCS_RECONNECT_MS = 2000;
    private static final Object MCS = new Object();
    private static int maxClones = DEFAULT_MAX_CLONES;
    private static int idleTimeoutSec = DEFAULT_IDLE_TIMEOUT_SEC;
    private static final Map<Integer, Long> lastUsedMs = new ConcurrentHashMap<>();
    private static final Runnable reaper = Profiles::reapTick;

    private Profiles() {}

    static synchronized void start(Context c) {
        appCtx = c.getApplicationContext();
        maxClones = defaultMaxClones();
        idleTimeoutSec = DEFAULT_IDLE_TIMEOUT_SEC;
        SharedPreferences sp = appCtx.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        if (sp.contains("maxClones")) maxClones = clampClones(sp.getInt("maxClones", maxClones));
        if (sp.contains("idleTimeoutSec")) idleTimeoutSec = clampIdle(sp.getInt("idleTimeoutSec", idleTimeoutSec));
        if (handler == null) {
            HandlerThread t = new HandlerThread("popcan-profiles");
            t.start();
            handler = new Handler(t.getLooper());
        }
        if (mcsThread == null) {
            mcsThread = new Thread(Profiles::mcsLoop, "popcan-mcs-wake");
            mcsThread.setDaemon(true);
            mcsThread.start();
        }
        scheduleReaper();
    }

    private static void mcsLoop() {
        while (true) {
            try (DataHelper h = DataHelper.open(new JSONObject().put("op", "mcs_events"), 0)) {
                while (true) {
                    JSONObject ev = h.next();
                    int u = ev.optInt("user", 0);
                    if (u > 0) wakeFromMcs(u);
                }
            } catch (Exception e) {
                SystemClock.sleep(MCS_RECONNECT_MS);
            }
        }
    }

    private static void wakeFromMcs(int userId) {
        try {
            synchronized (Profiles.class) {
                if (appCtx == null) return;
                UserManager um = appCtx.getSystemService(UserManager.class);
                if (findUser(um, userId) == null) return;
                startUser(um, userId);
                touch(userId);
            }
        } catch (Exception e) {
            Log.w(App.TAG, "mcs wake user " + userId + ": " + e);
        }
    }

    private static void setMcsStandby(int userId, boolean watch) {
        Handler h;
        Context c;
        synchronized (Profiles.class) {
            if (userId <= 0 || handler == null || appCtx == null) return;
            h = handler;
            c = appCtx;
        }
        h.post(() -> {
            try {
                synchronized (MCS) {
                    if (watch && !"real".equals(DeviceControl.gcmMode(c))) return;
                    mcsStandby(userId, watch);
                }
            } catch (Exception ignored) {
            }
        });
    }

    private static void mcsStandby(int userId, boolean watch) throws Exception {
        DataHelper.call(new JSONObject().put("op", "mcs_standby").put("user", userId).put("watch", watch), 5000);
    }

    static void dropMcsStandby(Context c) throws Exception {
        for (int user : cloneUsers(c)) {
            synchronized (MCS) {
                try {
                    mcsStandby(user, false);
                } catch (Server.Failure f) {
                    if (!"helper_unavailable".equals(f.code)) throw f;
                }
            }
        }
    }

    static synchronized void onGcmModeChanged(Context c, String mode) throws Exception {
        UserManager um = c.getSystemService(UserManager.class);
        boolean real = "real".equals(mode);
        for (Object u : users(um)) {
            int id = userId(u);
            if (id <= 0 || !TYPE_CLONE.equals(userType(u))) continue;
            if (!real) {
                setMcsStandby(id, false);
            } else if (!isRunning(um, of(id))) {
                setMcsStandby(id, true);
            }
        }
    }

    private static int defaultMaxClones() {
        try {
            int n = (Integer) Class.forName("android.os.SystemProperties")
                    .getMethod("getInt", String.class, int.class)
                    .invoke(null, "ro.popcan.max_clones", DEFAULT_MAX_CLONES);
            return clampClones(n);
        } catch (Throwable ignored) {
            return DEFAULT_MAX_CLONES;
        }
    }

    private static int clampClones(int n) {
        return Math.max(1, Math.min(Apps.MAX_USER, n));
    }

    private static int clampIdle(int s) {
        if (s <= 0) return 0;
        return Math.max(MIN_IDLE_TIMEOUT_SEC, Math.min(MAX_IDLE_TIMEOUT_SEC, s));
    }

    private static void scheduleReaper() {
        if (handler == null) return;
        handler.removeCallbacks(reaper);
        if (idleTimeoutSec > 0) handler.postDelayed(reaper, REAP_INTERVAL_MS);
    }

    static void touch(int userId) {
        if (userId > 0) lastUsedMs.put(userId, SystemClock.elapsedRealtime());
    }

    private static void reapTick() {
        try {
            reapIdle();
        } catch (Throwable t) {
            Log.w(App.TAG, "profiles reap: " + t);
        } finally {
            synchronized (Profiles.class) {
                scheduleReaper();
            }
        }
    }

    private static synchronized void reapIdle() throws Exception {
        if (appCtx == null || idleTimeoutSec <= 0) return;
        UserManager um = appCtx.getSystemService(UserManager.class);
        Set<Integer> active = activeTaskUsers(appCtx);
        long now = SystemClock.elapsedRealtime();
        long ttlMs = idleTimeoutSec * 1000L;
        for (Object u : users(um)) {
            int id = userId(u);
            if (id <= 0 || !TYPE_CLONE.equals(userType(u))) continue;
            if (active.contains(id) || !isRunning(um, of(id))) continue;
            Long seen = lastUsedMs.get(id);
            if (seen == null) {
                lastUsedMs.put(id, now);
                continue;
            }
            if (now - seen >= ttlMs) stopUser(um, id);
        }
    }

    static synchronized JSONObject list(Context c) throws Exception {
        UserManager um = c.getSystemService(UserManager.class);
        List<JSONObject> out = new ArrayList<>();
        for (Object u : users(um)) {
            out.add(toJson(c, um, u));
        }
        out.sort(Comparator.comparingInt(a -> a.optInt("user")));
        return new JSONObject().put("profiles", new JSONArray(out));
    }

    static JSONObject ensure(Context c, JSONObject p) throws Exception {
        JSONObject profile = started(c, p);
        int id = profile.getInt("user");
        boolean storage = awaitStorage(c, id);
        touch(id);
        return profile.put("running", isRunning(c.getSystemService(UserManager.class), of(id))).put("storage", storage);
    }

    private static synchronized JSONObject started(Context c, JSONObject p) throws Exception {
        UserManager um = c.getSystemService(UserManager.class);
        if (p.has("user")) {
            int userId = Apps.user(p);
            if (userId <= 0) throw new Server.Failure("bad_params", "user must be 1 to " + Apps.MAX_USER);
            Object existing = findUser(um, userId);
            if (existing == null) throw new Server.Failure("not_found", "no profile user " + userId);
            startUser(um, userId);
            touch(userId);
            return toJson(c, um, existing).put("created", false);
        }
        String name = null;
        if (p.has("name") && !p.isNull("name")) {
            Object raw = p.opt("name");
            if (!(raw instanceof String)) throw new Server.Failure("bad_params", "name must be a string");
            name = ((String) raw).trim();
            if (name.isEmpty() || name.length() > MAX_NAME || name.indexOf('\0') >= 0) {
                throw new Server.Failure("bad_params", "name must be 1 to " + MAX_NAME + " characters");
            }
            if (!p.optBoolean("fresh", false)) {
                for (Object u : users(um)) {
                    int id = userId(u);
                    if (id > 0 && TYPE_CLONE.equals(userType(u)) && name.equals(userName(u))) {
                        startUser(um, id);
                        touch(id);
                        return toJson(c, um, u).put("created", false);
                    }
                }
            }
        }
        int clones = 0;
        int maxId = 0;
        for (Object u : users(um)) {
            int id = userId(u);
            maxId = Math.max(maxId, id);
            if (id > 0 && TYPE_CLONE.equals(userType(u))) clones++;
        }
        if (clones >= maxClones) {
            throw new Server.Failure("rejected", "at most " + maxClones + " clone profiles");
        }
        if (name == null) name = "clone-" + (maxId + 1);
        Object created;
        try {
            created = UserManager.class.getMethod("createProfileForUserEvenWhenDisallowed",
                    String.class, String.class, int.class, int.class, String[].class)
                    .invoke(um, name, TYPE_CLONE, 0, 0, null);
        } catch (InvocationTargetException e) {
            throw new Server.Failure("rejected", "cannot create clone profile: " + e.getCause());
        }
        if (created == null) {
            throw new Server.Failure("rejected", "cannot create clone profile");
        }
        int id = userId(created);
        PermissionPolicy.forgetUser(id);
        startUser(um, id);
        touch(id);
        return toJson(c, um, created).put("created", true);
    }

    static synchronized void require(Context c, int userId) throws Server.Failure {
        if (userId == 0) return;
        UserManager um = c.getSystemService(UserManager.class);
        try {
            if (findUser(um, userId) == null) throw new Server.Failure("not_found", "no profile user " + userId);
            startUser(um, userId);
            touch(userId);
        } catch (Server.Failure f) {
            throw f;
        } catch (Exception e) {
            throw new Server.Failure("internal", "profile user " + userId + ": " + e);
        }
    }

    static synchronized JSONObject remove(Context c, JSONObject p) throws Exception {
        if (!p.has("user")) throw new Server.Failure("bad_params", "user is required");
        int userId = Apps.user(p);
        if (userId == 0) throw new Server.Failure("rejected", "cannot remove primary user 0");
        UserManager um = c.getSystemService(UserManager.class);
        if (findUser(um, userId) == null) throw new Server.Failure("not_found", "no profile user " + userId);
        boolean ok = (Boolean) UserManager.class.getMethod("removeUser", int.class).invoke(um, userId);
        if (!ok) throw new Server.Failure("rejected", "cannot remove user " + userId);
        removed(c, userId);
        return new JSONObject().put("user", userId).put("removed", true);
    }

    static void removed(Context c, int userId) {
        if (userId <= 0) return;
        lastUsedMs.remove(userId);
        Clones.forget(userId);
        PermissionPolicy.forgetUser(userId);
        Network.packagesChanged();
        setMcsStandby(userId, false);
        if (handler != null) whenGone(c.getApplicationContext(), userId, SystemClock.elapsedRealtime() + GONE_TIMEOUT_MS);
    }

    private static void whenGone(Context c, int userId, long deadline) {
        handler.post(() -> {
            try {
                if (!withRemoved(c).contains(userId)) {
                    Network.profileGone();
                    Nfc.refreshCards(c);
                } else if (SystemClock.elapsedRealtime() < deadline) {
                    handler.postDelayed(() -> whenGone(c, userId, deadline), GONE_POLL_MS);
                } else {
                    Log.w(App.TAG, "profile user " + userId + " is still being removed");
                }
            } catch (Exception e) {
                Log.w(App.TAG, "after removing user " + userId + ": " + e);
            }
        });
    }

    static synchronized JSONObject stop(Context c, JSONObject p) throws Exception {
        UserManager um = c.getSystemService(UserManager.class);
        JSONArray stopped = new JSONArray();
        if (p.has("user")) {
            int userId = Apps.user(p);
            if (userId <= 0) throw new Server.Failure("bad_params", "user must be 1 to " + Apps.MAX_USER);
            if (findUser(um, userId) == null) throw new Server.Failure("not_found", "no profile user " + userId);
            if (isRunning(um, of(userId))) {
                stopUser(um, userId);
                stopped.put(userId);
            }
            return new JSONObject().put("user", userId).put("stopped", true).put("stoppedUsers", stopped);
        }
        if (p.optBoolean("idle", false)) {
            Set<Integer> active = activeTaskUsers(c);
            for (Object u : users(um)) {
                int id = userId(u);
                if (id <= 0 || !TYPE_CLONE.equals(userType(u)) || active.contains(id)) continue;
                if (isRunning(um, of(id))) {
                    stopUser(um, id);
                    stopped.put(id);
                }
            }
            return new JSONObject().put("stopped", true).put("stoppedUsers", stopped);
        }
        throw new Server.Failure("bad_params", "pass user or idle:true");
    }

    static synchronized JSONObject policy(Context c, JSONObject p) throws Exception {
        SharedPreferences sp = c.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        SharedPreferences.Editor ed = sp.edit();
        if (p.has("maxClones")) {
            if (!(p.opt("maxClones") instanceof Number)) throw new Server.Failure("bad_params", "maxClones must be an integer");
            int n = p.getInt("maxClones");
            if (n < 1 || n > Apps.MAX_USER) throw new Server.Failure("bad_params", "maxClones must be 1 to " + Apps.MAX_USER);
            maxClones = n;
            ed.putInt("maxClones", n);
        }
        if (p.has("idleTimeoutSec")) {
            if (!(p.opt("idleTimeoutSec") instanceof Number)) throw new Server.Failure("bad_params", "idleTimeoutSec must be an integer");
            int s = p.getInt("idleTimeoutSec");
            if (s != 0 && (s < MIN_IDLE_TIMEOUT_SEC || s > MAX_IDLE_TIMEOUT_SEC)) {
                throw new Server.Failure("bad_params", "idleTimeoutSec must be 0 or " + MIN_IDLE_TIMEOUT_SEC + " to " + MAX_IDLE_TIMEOUT_SEC);
            }
            idleTimeoutSec = s;
            ed.putInt("idleTimeoutSec", s);
        }
        ed.commit();
        scheduleReaper();
        UserManager um = c.getSystemService(UserManager.class);
        int active = 0;
        int total = 0;
        for (Object u : users(um)) {
            int id = userId(u);
            if (id > 0 && TYPE_CLONE.equals(userType(u))) {
                total++;
                if (isRunning(um, of(id))) active++;
            }
        }
        return new JSONObject()
                .put("maxClones", maxClones)
                .put("idleTimeoutSec", idleTimeoutSec)
                .put("activeClones", active)
                .put("totalClones", total);
    }

    static JSONObject install(Context c, JSONObject p) throws Exception {
        String pkg = Limits.id(p, "package");
        if (!p.has("user")) throw new Server.Failure("bad_params", "user is required");
        int userId = Apps.user(p);
        if (userId <= 0) throw new Server.Failure("bad_params", "user must be 1 to " + Apps.MAX_USER);
        try {
            Apps.packageUid(c, pkg, 0);
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed in primary user");
        }
        require(c, userId);
        Heard.install(c, pkg, userId);
        PermissionPolicy.reconcileUser(pkg, userId, false);
        Network.packagesChanged();
        return new JSONObject().put("package", pkg).put("user", userId);
    }

    static void link(Context c, String pkg, int userId) throws Exception {
        if (userId != 0 && !cloneUsers(c).contains(userId)) throw new Server.Failure("not_found", "no profile user " + userId);
        int status;
        try {
            status = (Integer) PackageManager.class.getMethod("installExistingPackageAsUser", String.class, int.class)
                    .invoke(c.getPackageManager(), pkg, userId);
        } catch (InvocationTargetException e) {
            throw new Server.Failure("rejected", "installExistingPackageAsUser " + pkg + ": " + e.getCause());
        }
        if (status != INSTALL_SUCCEEDED) {
            throw new Server.Failure("rejected", "installExistingPackageAsUser " + pkg + " status " + status);
        }
    }

    static PackageManager pm(Context c, int userId) throws Exception {
        return as(c, userId).getPackageManager();
    }

    static Context as(Context c, int userId) throws Exception {
        if (userId == Clones.user()) return c;
        return (Context) Context.class.getMethod("createContextAsUser", UserHandle.class, int.class).invoke(c, of(userId), 0);
    }

    static int named(Context c, JSONObject p) throws Server.Failure {
        int userId = Apps.user(p);
        if (userId != 0 && !cloneUsers(c).contains(userId)) throw new Server.Failure("not_found", "no profile user " + userId);
        return userId;
    }

    static List<Integer> userIds(Context c) {
        List<Integer> ids = new ArrayList<>();
        try {
            for (Object u : users(c.getSystemService(UserManager.class))) {
                ids.add(userId(u));
            }
        } catch (Exception e) {
            ids.add(0);
        }
        if (ids.isEmpty()) ids.add(0);
        return ids;
    }

    static List<Integer> withRemoved(Context c) throws Exception {
        List<Integer> ids = new ArrayList<>();
        for (Object u : (List<?>) UserManager.class.getMethod("getUsers", boolean.class, boolean.class, boolean.class)
                .invoke(c.getSystemService(UserManager.class), false, false, true)) {
            ids.add(userId(u));
        }
        return ids;
    }

    static List<Integer> cloneUsers(Context c) {
        List<Integer> ids = new ArrayList<>();
        try {
            for (Object u : users(c.getSystemService(UserManager.class))) {
                int id = userId(u);
                if (id > 0 && TYPE_CLONE.equals(userType(u))) ids.add(id);
            }
        } catch (Exception ignored) {
        }
        return ids;
    }

    private static Set<Integer> activeTaskUsers(Context c) {
        Set<Integer> out = new HashSet<>();
        try {
            for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(256)) {
                int u = Browser.user(t);
                if (u > 0) {
                    out.add(u);
                    touch(u);
                }
            }
        } catch (Throwable ignored) {
        }
        return out;
    }

    private static List<?> users(UserManager um) throws Exception {
        Object res = UserManager.class.getMethod("getUsers").invoke(um);
        return res instanceof List<?> ? (List<?>) res : List.of();
    }

    private static Object findUser(UserManager um, int userId) throws Exception {
        for (Object u : users(um)) {
            if (userId(u) == userId) return u;
        }
        return null;
    }

    private static void startUser(UserManager um, int userId) throws Exception {
        setMcsStandby(userId, false);
        Services.applyUser(userId);
        Clones.ensure(appCtx, userId);
        UserHandle handle = of(userId);
        if (isRunning(um, handle) && isUnlocked(um, handle)) return;
        Object am = ActivityManager.class.getMethod("getService").invoke(null);
        boolean started;
        try {
            started = (Boolean) am.getClass().getMethod("startProfile", int.class).invoke(am, userId);
        } catch (InvocationTargetException e) {
            if (e.getCause() instanceof IllegalArgumentException) {
                started = (Boolean) am.getClass().getMethod("startUserInBackground", int.class).invoke(am, userId);
            } else {
                throw e;
            }
        }
        if (!started && !isRunning(um, handle)) {
            throw new Server.Failure("rejected", "failed to start user " + userId);
        }
        long deadline = SystemClock.uptimeMillis() + START_TIMEOUT_MS;
        LockedAgain locked = new LockedAgain();
        while (SystemClock.uptimeMillis() < deadline) {
            boolean running = isRunning(um, handle);
            if (running && isUnlocked(um, handle)) return;
            if (locked.unlockNow(SystemClock.uptimeMillis(), running && !hasKey(userId))) unlock(am, userId);
            SystemClock.sleep(50);
        }
        throw new Server.Failure("timeout", "profile user " + userId + " did not unlock");
    }

    private static void stopUser(UserManager um, int userId) throws Exception {
        UserHandle handle = of(userId);
        if (!isRunning(um, handle)) {
            setMcsStandby(userId, true);
            return;
        }
        Object am = ActivityManager.class.getMethod("getService").invoke(null);
        boolean stopped = false;
        try {
            stopped = (Boolean) am.getClass().getMethod("stopProfile", int.class).invoke(am, userId);
        } catch (InvocationTargetException e) {
            if (!(e.getCause() instanceof IllegalArgumentException)) throw e;
        }
        if (!stopped && isRunning(um, handle)) {
            try {
                Class<?> cb = Class.forName("android.app.IStopUserCallback");
                am.getClass().getMethod("stopUser", int.class, boolean.class, cb).invoke(am, userId, true, null);
            } catch (Throwable ignored) {
            }
        }
        long deadline = SystemClock.uptimeMillis() + STOP_TIMEOUT_MS;
        while (SystemClock.uptimeMillis() < deadline) {
            if (!isRunning(um, handle)) {
                setMcsStandby(userId, true);
                return;
            }
            SystemClock.sleep(50);
        }
    }

    private static boolean hasKey(int userId) throws Exception {
        return (Boolean) StorageManager.class.getMethod("isCeStorageUnlocked", int.class).invoke(null, userId);
    }

    private static void unlock(Object am, int userId) throws Exception {
        Log.i(App.TAG, "profile " + userId + " was locked while it started, unlocking it again");
        am.getClass().getMethod("unlockUser2", int.class, Class.forName("android.os.IProgressListener")).invoke(am, userId, null);
    }

    private static boolean isRunning(UserManager um, UserHandle handle) throws Exception {
        return (Boolean) UserManager.class.getMethod("isUserRunning", UserHandle.class).invoke(um, handle);
    }

    private static boolean isUnlocked(UserManager um, UserHandle handle) throws Exception {
        return (Boolean) UserManager.class.getMethod("isUserUnlocked", UserHandle.class).invoke(um, handle);
    }

    static UserHandle of(int userId) throws Exception {
        return (UserHandle) UserHandle.class.getMethod("of", int.class).invoke(null, userId);
    }

    private static int userId(Object u) throws Exception {
        return u.getClass().getField("id").getInt(u);
    }

    private static String userName(Object u) throws Exception {
        Object v = u.getClass().getField("name").get(u);
        return v == null ? "" : String.valueOf(v);
    }

    private static String userType(Object u) throws Exception {
        Object v = u.getClass().getField("userType").get(u);
        return v == null ? "" : String.valueOf(v);
    }

    static boolean hasStorage(Context c, int userId) throws Exception {
        List<?> volumes = (List<?>) StorageManager.class.getMethod("getVolumes").invoke(c.getSystemService(StorageManager.class));
        for (Object v : volumes) {
            Class<?> type = v.getClass();
            if (type.getField("type").getInt(v) == VOLUME_EMULATED && type.getField("mountUserId").getInt(v) == userId
                    && type.getField("state").getInt(v) == VOLUME_MOUNTED) return true;
        }
        return false;
    }

    private static boolean awaitStorage(Context c, int userId) throws Exception {
        UserManager um = c.getSystemService(UserManager.class);
        long deadline = SystemClock.uptimeMillis() + STORAGE_TIMEOUT_MS;
        while (!hasStorage(c, userId)) {
            if (SystemClock.uptimeMillis() >= deadline || !isRunning(um, of(userId))) {
                Log.w(App.TAG, "profile " + userId + " has no shared storage");
                return false;
            }
            SystemClock.sleep(50);
        }
        return true;
    }

    private static JSONObject toJson(Context c, UserManager um, Object u) throws Exception {
        int id = userId(u);
        String rawType = userType(u);
        String type = id == 0 ? "owner" : (TYPE_CLONE.equals(rawType) ? "clone" : rawType);
        return new JSONObject()
                .put("user", id)
                .put("type", type)
                .put("name", userName(u))
                .put("running", isRunning(um, of(id)))
                .put("storage", hasStorage(c, id));
    }
}
