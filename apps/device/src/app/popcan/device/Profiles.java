package app.popcan.device;

import android.app.ActivityManager;
import android.content.Context;
import android.content.pm.PackageManager;
import android.os.SystemClock;
import android.os.UserHandle;
import android.os.UserManager;
import java.lang.reflect.InvocationTargetException;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import org.json.JSONArray;
import org.json.JSONObject;

final class Profiles {
    static final String TYPE_CLONE = "android.os.usertype.profile.CLONE";
    private static final int INSTALL_SUCCEEDED = 1;
    private static final int MAX_NAME = 64;
    private static final long START_TIMEOUT_MS = 15000;

    private Profiles() {}

    static synchronized JSONObject list(Context c) throws Exception {
        UserManager um = c.getSystemService(UserManager.class);
        List<JSONObject> out = new ArrayList<>();
        for (Object u : users(um)) {
            out.add(toJson(um, u));
        }
        out.sort(Comparator.comparingInt(a -> a.optInt("user")));
        return new JSONObject().put("profiles", new JSONArray(out));
    }

    static synchronized JSONObject ensure(Context c, JSONObject p) throws Exception {
        UserManager um = c.getSystemService(UserManager.class);
        if (p.has("user")) {
            int userId = Apps.user(p);
            if (userId <= 0) throw new Server.Failure("bad_params", "user must be 1 to 99");
            Object existing = findUser(um, userId);
            if (existing == null) throw new Server.Failure("not_found", "no profile user " + userId);
            startUser(um, userId);
            return toJson(um, existing).put("created", false);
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
                        return toJson(um, u).put("created", false);
                    }
                }
            }
        }
        if (name == null) {
            int maxId = 0;
            for (Object u : users(um)) maxId = Math.max(maxId, userId(u));
            name = "clone-" + (maxId + 1);
        }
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
        startUser(um, id);
        return toJson(um, created).put("created", true);
    }

    static synchronized void require(Context c, int userId) throws Server.Failure {
        if (userId == 0) return;
        UserManager um = c.getSystemService(UserManager.class);
        try {
            if (findUser(um, userId) == null) throw new Server.Failure("not_found", "no profile user " + userId);
            startUser(um, userId);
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
        Network.packagesChanged();
        return new JSONObject().put("user", userId).put("removed", true);
    }

    static JSONObject install(Context c, JSONObject p) throws Exception {
        String pkg = Limits.id(p, "package");
        if (!p.has("user")) throw new Server.Failure("bad_params", "user is required");
        int userId = Apps.user(p);
        if (userId <= 0) throw new Server.Failure("bad_params", "user must be 1 to 99");
        try {
            Apps.packageUid(c, pkg, 0);
        } catch (PackageManager.NameNotFoundException e) {
            throw new Server.Failure("not_found", pkg + " is not installed in primary user");
        }
        require(c, userId);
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
        PermissionPolicy.reconcileUser(pkg, userId);
        Network.packagesChanged();
        return new JSONObject().put("package", pkg).put("user", userId);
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
        while (SystemClock.uptimeMillis() < deadline) {
            if (isRunning(um, handle) && isUnlocked(um, handle)) return;
            SystemClock.sleep(50);
        }
        throw new Server.Failure("timeout", "profile user " + userId + " did not unlock");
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

    private static JSONObject toJson(UserManager um, Object u) throws Exception {
        int id = userId(u);
        String rawType = userType(u);
        String type = id == 0 ? "owner" : (TYPE_CLONE.equals(rawType) ? "clone" : rawType);
        return new JSONObject()
                .put("user", id)
                .put("type", type)
                .put("name", userName(u))
                .put("running", isRunning(um, of(id)));
    }
}
