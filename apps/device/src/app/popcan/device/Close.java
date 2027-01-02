package app.popcan.device;

import android.app.ActivityManager;
import android.app.Notification;
import android.app.TaskInfo;
import android.content.ComponentName;
import android.content.Context;
import android.media.AudioManager;
import android.media.AudioPlaybackConfiguration;
import android.media.AudioRecordingConfiguration;
import android.media.session.MediaController;
import android.media.session.MediaSessionManager;
import android.media.session.PlaybackState;
import android.os.SystemClock;
import android.os.UserHandle;
import android.provider.Settings;
import android.service.notification.StatusBarNotification;
import android.telecom.TelecomManager;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import java.util.TreeSet;
import org.json.JSONArray;
import org.json.JSONObject;

/** What a swipe in the recent apps does: the tasks go, then the process, and the app still gets its pushes and alarms. */
final class Close {
    private static final long GONE_MS = 2000, START_MS = 2000, STEP_MS = 100;
    private static final int MAX_WATCHED = 64, TASKS = 1000;
    private static final int PLAYER_JAM_SOUNDPOOL = 3;

    private Close() {}

    static JSONObject close(Context c, JSONObject p) throws Exception {
        int user = Apps.user(p);
        String pkg = Apps.installed(c, p, user);
        int uid = Apps.packageUid(c, pkg, user);
        String refusal = PlatformClose.refusal(pkg, user, uid, c.getPackageName());
        if (refusal != null) throw new Server.Failure("rejected", refusal);
        Set<Integer> watched = watched(p);
        JSONObject out = new JSONObject().put("package", pkg);
        if (user != 0) out.put("user", user);
        long started = SystemClock.uptimeMillis() + START_MS;
        while (PlatformClose.starting(pkg, user, fronts(c), Apps.runs(c, pkg, user)) && SystemClock.uptimeMillis() < started) SystemClock.sleep(STEP_MS);
        String kept = PlatformClose.keptTwice(pkg, user, uid, () -> seen(c, pkg, user, watched), () -> thaw(pkg, user));
        if (kept != null) return out.put("closed", false).put("tasks", 0).put("running", Apps.runs(c, pkg, user)).put("kept", kept);
        Set<Integer> tasks = tasks(c, pkg, user);
        for (int t : tasks) Browser.removeTask(t);
        ActivityManager am = Profiles.as(c, user).getSystemService(ActivityManager.class);
        long until = SystemClock.uptimeMillis() + GONE_MS;
        boolean open, running;
        for (;;) {
            open = !tasks(c, pkg, user).isEmpty();
            if (!open) am.killBackgroundProcesses(pkg);
            running = Apps.runs(c, pkg, user);
            if (!open && !running || SystemClock.uptimeMillis() >= until) break;
            SystemClock.sleep(STEP_MS);
        }
        return out.put("closed", !open).put("tasks", tasks.size()).put("running", running);
    }

    private static Set<Integer> watched(JSONObject p) throws Server.Failure {
        Set<Integer> out = new HashSet<>();
        if (!p.has("watched")) return out;
        JSONArray a = p.optJSONArray("watched");
        if (a == null || a.length() > MAX_WATCHED) throw new Server.Failure("bad_params", "watched must be a list of at most " + MAX_WATCHED + " displays");
        for (int i = 0; i < a.length(); i++) {
            if (!(a.opt(i) instanceof Integer) || a.optInt(i) < 0) throw new Server.Failure("bad_params", "watched must name displays");
            out.add(a.optInt(i));
        }
        return out;
    }

    private static void thaw(String pkg, int user) throws Exception {
        JSONObject req = new JSONObject().put("op", "freeze").put("package", pkg).put("frozen", false);
        if (user != 0) req.put("user", user);
        DataHelper.call(req, 10000);
    }

    private static String base(TaskInfo t) {
        ComponentName n = t.baseActivity != null ? t.baseActivity : t.baseIntent.getComponent();
        return n == null ? null : n.getPackageName();
    }

    @SuppressWarnings("deprecation")
    private static Set<Integer> tasks(Context c, String pkg, int user) {
        ActivityManager am = c.getSystemService(ActivityManager.class);
        List<TaskInfo> all = new ArrayList<>(am.getRecentTasks(TASKS, ActivityManager.RECENT_WITH_EXCLUDED));
        all.addAll(am.getRunningTasks(TASKS));
        Set<Integer> out = new TreeSet<>();
        for (TaskInfo t : all) if (pkg.equals(base(t)) && Browser.user(t) == user) out.add(t.taskId);
        return out;
    }

    private static PlatformClose.Seen seen(Context c, String pkg, int user, Set<Integer> watched) throws Exception {
        PlatformClose.Seen s = new PlatformClose.Seen();
        s.watched = watched;
        s.tasks = fronts(c);
        AudioManager am = c.getSystemService(AudioManager.class);
        s.talking = am.getMode() != AudioManager.MODE_NORMAL;
        TelecomManager tm = c.getSystemService(TelecomManager.class);
        s.dialer = s.talking && tm != null ? tm.getDefaultDialerPackage() : null;
        s.playing = playing(c, am, pkg, user);
        s.recording = new HashSet<>();
        for (AudioRecordingConfiguration rc : am.getActiveRecordingConfigurations()) {
            s.recording.add((Integer) AudioRecordingConfiguration.class.getMethod("getClientUid").invoke(rc));
        }
        s.calling = new HashSet<>();
        for (StatusBarNotification n : Notifications.active()) {
            if (Notification.CATEGORY_CALL.equals(n.getNotification().category)) s.calling.add(n.getUid());
        }
        s.services = new HashSet<>();
        for (ActivityManager.RunningServiceInfo r : services(c)) if (r.foreground) s.services.add(r.uid);
        s.home = new HashSet<>(home(c, user));
        s.keyboards = PlatformClose.keyboards(Settings.Secure.getString(Profiles.as(c, user).getContentResolver(), Settings.Secure.ENABLED_INPUT_METHODS));
        return s;
    }

    private static List<PlatformClose.Task> fronts(Context c) {
        List<PlatformClose.Task> out = new ArrayList<>();
        Set<Integer> displays = new HashSet<>();
        for (ActivityManager.RunningTaskInfo t : c.getSystemService(ActivityManager.class).getRunningTasks(TASKS)) {
            boolean top = displays.add(Browser.display(t));
            out.add(new PlatformClose.Task(Browser.display(t), Browser.user(t), top || t.isVisible(), base(t),
                    t.topActivity == null ? null : t.topActivity.getPackageName()));
        }
        return out;
    }

    private static Set<Integer> playing(Context c, AudioManager am, String pkg, int user) throws Exception {
        Set<Integer> out = new HashSet<>();
        for (AudioPlaybackConfiguration pc : am.getActivePlaybackConfigurations()) {
            Class<?> k = AudioPlaybackConfiguration.class;
            // A SoundPool never reports that its short sounds ended.
            if ((Integer) k.getMethod("getPlayerType").invoke(pc) == PLAYER_JAM_SOUNDPOOL) continue;
            if ((Boolean) k.getMethod("isActive").invoke(pc)) out.add((Integer) k.getMethod("getClientUid").invoke(pc));
        }
        List<?> sessions = (List<?>) MediaSessionManager.class.getMethod("getActiveSessionsForUser", ComponentName.class, UserHandle.class)
                .invoke(c.getSystemService(MediaSessionManager.class), null, Profiles.of(user));
        for (Object o : sessions) {
            PlaybackState st = ((MediaController) o).getPlaybackState();
            if (st != null && st.isActive() && pkg.equals(((MediaController) o).getPackageName())) out.add(Apps.packageUid(c, pkg, user));
        }
        return out;
    }

    @SuppressWarnings("deprecation")
    private static List<ActivityManager.RunningServiceInfo> services(Context c) {
        return c.getSystemService(ActivityManager.class).getRunningServices(Integer.MAX_VALUE);
    }

    private static List<String> home(Context c, int user) throws Exception {
        Class<?> k = Class.forName("android.app.role.RoleManager");
        List<?> holders = (List<?>) k.getMethod("getRoleHoldersAsUser", String.class, UserHandle.class)
                .invoke(c.getSystemService(k), "android.app.role.HOME", Profiles.of(user));
        return Arrays.asList(holders.toArray(new String[0]));
    }
}
