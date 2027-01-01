package app.popcan.device;

import android.app.ActivityOptions;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.RemoteInput;
import android.app.StatusBarManager;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.drawable.BitmapDrawable;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.Icon;
import android.os.Bundle;
import android.os.Parcelable;
import android.service.notification.NotificationListenerService;
import android.service.notification.StatusBarNotification;
import android.util.Base64;
import android.util.Log;
import java.io.ByteArrayOutputStream;
import java.util.ArrayList;
import java.util.List;
import org.json.JSONArray;
import org.json.JSONObject;

final class Notifications {
    private static final int DISABLE_NOTIFICATION_ICONS = 0x00020000;
    private static final int DISABLE_NOTIFICATION_ALERTS = 0x00040000;
    private static final int DISABLE2_NOTIFICATION_SHADE = 1 << 2;
    private static final int ICON_MAX = 512;
    private static final int FLAG_FSI_REQUESTED_BUT_DENIED = 0x00004000;
    private static volatile Listener listener;

    static void start(Context c) {
        ComponentName me = new ComponentName(c, Listener.class);
        try {
            NotificationManager nm = c.getSystemService(NotificationManager.class);
            if (!nm.isNotificationListenerAccessGranted(me)) {
                NotificationManager.class.getMethod("setNotificationListenerAccessGranted", ComponentName.class, boolean.class)
                        .invoke(nm, me, true);
            }
        } catch (ReflectiveOperationException | RuntimeException e) {
            Log.w(App.TAG, "notification listener: " + e);
        }
        applyHidden(c);
    }

    private static SharedPreferences prefs(Context c) {
        return c.getSharedPreferences("notifications", Context.MODE_PRIVATE);
    }

    private static void applyHidden(Context c) {
        boolean hide = prefs(c).getBoolean("hideOnDevice", true);
        StatusBarManager sb = c.getSystemService(StatusBarManager.class);
        try {
            StatusBarManager.class.getMethod("disable", int.class).invoke(sb,
                    hide ? DISABLE_NOTIFICATION_ICONS | DISABLE_NOTIFICATION_ALERTS : 0);
            StatusBarManager.class.getMethod("disable2", int.class).invoke(sb, hide ? DISABLE2_NOTIFICATION_SHADE : 0);
        } catch (ReflectiveOperationException e) {
            Log.w(App.TAG, "status bar: " + e);
        }
    }

    static JSONObject settings(Context c, JSONObject p) throws Exception {
        if (p.has("hideOnDevice")) {
            prefs(c).edit().putBoolean("hideOnDevice", p.getBoolean("hideOnDevice")).commit();
            App.instance.main.post(() -> applyHidden(c));
        }
        return new JSONObject().put("hideOnDevice", prefs(c).getBoolean("hideOnDevice", true))
                .put("connected", listener != null);
    }

    private static Listener live() throws Server.Failure {
        Listener l = listener;
        if (l == null) throw new Server.Failure("not_ready", "the notification listener is not connected");
        return l;
    }

    private static StatusBarNotification find(JSONObject p) throws Server.Failure {
        String key = Limits.id(p, "key");
        int user = Apps.user(p);
        StatusBarNotification[] a = live().getActiveNotifications(new String[] {key});
        if (a == null || a.length == 0 || a[0] == null || user(a[0]) != user) {
            throw new Server.Failure("not_found", "no notification " + key + (user != 0 ? " in user " + user : ""));
        }
        return a[0];
    }

    private static int user(StatusBarNotification s) {
        return Math.max(0, s.getUserId());
    }

    private static JSONObject named(JSONObject o, StatusBarNotification s) throws Exception {
        return user(s) == 0 ? o : o.put("user", user(s));
    }

    static StatusBarNotification[] active() throws Server.Failure {
        StatusBarNotification[] all = live().getActiveNotifications();
        return all == null ? new StatusBarNotification[0] : all;
    }

    static JSONObject list(Context c) throws Exception {
        Listener l = live();
        JSONArray out = new JSONArray();
        StatusBarNotification[] all = l.getActiveNotifications();
        if (all != null) {
            for (StatusBarNotification s : all) out.put(describe(l, s, l.getCurrentRanking()));
        }
        return new JSONObject().put("notifications", out);
    }

    private static Bundle sendOptions() {
        return ActivityOptions.makeBasic()
                .setPendingIntentBackgroundActivityStartMode(ActivityOptions.MODE_BACKGROUND_ACTIVITY_START_ALLOWED).toBundle();
    }

    static JSONObject open(Context c, JSONObject p) throws Exception {
        StatusBarNotification s = find(p);
        Notification n = s.getNotification();
        if (n.contentIntent == null) throw new Server.Failure("rejected", "the notification has no content intent");
        n.contentIntent.send(c, 0, null, null, null, null, sendOptions());
        if ((n.flags & Notification.FLAG_AUTO_CANCEL) != 0) live().cancelNotification(s.getKey());
        return new JSONObject();
    }

    static JSONObject action(Context c, JSONObject p) throws Exception {
        StatusBarNotification s = find(p);
        Notification.Action[] actions = s.getNotification().actions;
        int i = p.optInt("index", -1);
        if (actions == null || i < 0 || i >= actions.length) throw new Server.Failure("bad_params", "no action " + i);
        Notification.Action a = actions[i];
        if (a.actionIntent == null) throw new Server.Failure("rejected", "the action has no intent");
        Intent fill = null;
        RemoteInput[] inputs = a.getRemoteInputs();
        JSONObject given = p.optJSONObject("inputs");
        if (inputs != null && inputs.length > 0) {
            if (given == null) throw new Server.Failure("bad_params", "the action needs inputs");
            Bundle results = new Bundle();
            for (RemoteInput r : inputs) {
                if (given.has(r.getResultKey())) results.putCharSequence(r.getResultKey(), Limits.text(given, r.getResultKey()));
            }
            if (results.isEmpty()) throw new Server.Failure("bad_params", "no input matches the action's result keys");
            fill = new Intent();
            RemoteInput.addResultsToIntent(inputs, fill, results);
            RemoteInput.setResultsSource(fill, RemoteInput.SOURCE_FREE_FORM_INPUT);
        }
        a.actionIntent.send(c, 0, fill, null, null, null, sendOptions());
        return new JSONObject();
    }

    static JSONObject dismiss(JSONObject p) throws Exception {
        if (p.optBoolean("all")) {
            Listener l = live();
            int user = Apps.user(p);
            List<String> keys = new ArrayList<>();
            StatusBarNotification[] all = l.getActiveNotifications();
            if (all != null) {
                for (StatusBarNotification s : all) {
                    if (user(s) == user && s.isClearable() && !Agents.kept(s.getPackageName())) keys.add(s.getKey());
                }
            }
            if (!keys.isEmpty()) l.cancelNotifications(keys.toArray(new String[0]));
        } else {
            live().cancelNotification(find(p).getKey());
        }
        return new JSONObject();
    }

    static JSONObject snooze(JSONObject p) throws Exception {
        long ms = p.optLong("ms", 0);
        if (ms <= 0) throw new Server.Failure("bad_params", "ms must be positive");
        live().snoozeNotification(find(p).getKey(), ms);
        return new JSONObject();
    }

    static JSONObject icon(Context c, JSONObject p) throws Exception {
        StatusBarNotification s = find(p);
        c = Profiles.as(c, user(s));
        Notification n = s.getNotification();
        String which = p.optString("which", "small");
        Drawable d = null;
        switch (which) {
            case "small":
                d = load(c, n.getSmallIcon());
                break;
            case "large":
                d = load(c, n.getLargeIcon());
                break;
            case "picture":
                Parcelable pic = n.extras.getParcelable(Notification.EXTRA_PICTURE_ICON, Icon.class);
                if (pic != null) d = load(c, (Icon) pic);
                Bitmap bm = n.extras.getParcelable(Notification.EXTRA_PICTURE, Bitmap.class);
                if (d == null && bm != null) d = new BitmapDrawable(c.getResources(), bm);
                break;
            case "app":
                try {
                    d = c.getPackageManager().getApplicationIcon(s.getPackageName());
                } catch (PackageManager.NameNotFoundException e) {
                    d = null;
                }
                break;
            default:
                throw new Server.Failure("bad_params", "which is small, large, picture or app");
        }
        if (d == null) throw new Server.Failure("not_found", "no " + which + " icon");
        return named(new JSONObject().put("key", s.getKey()).put("which", which).put("png", png(d)), s);
    }

    private static Drawable load(Context c, Icon i) {
        return i == null ? null : i.loadDrawable(c);
    }

    private static String png(Drawable d) {
        int w = d.getIntrinsicWidth() > 0 ? d.getIntrinsicWidth() : 96;
        int h = d.getIntrinsicHeight() > 0 ? d.getIntrinsicHeight() : 96;
        float k = Math.min(1f, (float) ICON_MAX / Math.max(w, h));
        w = Math.max(1, Math.round(w * k));
        h = Math.max(1, Math.round(h * k));
        Bitmap b = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888);
        d.setBounds(0, 0, w, h);
        d.draw(new Canvas(b));
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        b.compress(Bitmap.CompressFormat.PNG, 100, out);
        b.recycle();
        return Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP);
    }

    private static void text(JSONObject o, String key, CharSequence v) throws Exception {
        if (v != null && v.length() > 0) o.put(key, v.toString());
    }

    static JSONObject describe(NotificationListenerService l, StatusBarNotification s, NotificationListenerService.RankingMap ranking)
            throws Exception {
        Notification n = s.getNotification();
        Bundle x = n.extras;
        JSONObject o = new JSONObject();
        named(o.put("key", s.getKey()).put("package", s.getPackageName()).put("id", s.getId()), s);
        if (s.getTag() != null) o.put("tag", s.getTag());
        o.put("postTime", s.getPostTime());
        if (n.when != 0) o.put("when", n.when);
        try {
            PackageManager pm = Profiles.pm(l, user(s));
            o.put("appLabel", String.valueOf(pm.getApplicationLabel(pm.getApplicationInfo(s.getPackageName(), 0))));
        } catch (Exception ignored) {
        }
        NotificationListenerService.Ranking r = new NotificationListenerService.Ranking();
        if (ranking == null) ranking = l.getCurrentRanking();
        if (ranking != null && ranking.getRanking(s.getKey(), r)) {
            NotificationChannel ch = r.getChannel();
            if (ch != null) {
                JSONObject c = new JSONObject().put("id", ch.getId()).put("importance", ch.getImportance());
                text(c, "name", ch.getName());
                o.put("channel", c);
            }
            o.put("importance", r.getImportance());
        }
        text(o, "category", n.category);
        text(o, "group", n.getGroup());
        o.put("groupSummary", (n.flags & Notification.FLAG_GROUP_SUMMARY) != 0);
        o.put("ongoing", s.isOngoing()).put("clearable", s.isClearable());
        o.put("foregroundService", (n.flags & Notification.FLAG_FOREGROUND_SERVICE) != 0);
        o.put("fullScreen", n.fullScreenIntent != null || (n.flags & FLAG_FSI_REQUESTED_BUT_DENIED) != 0);
        o.put("visibility", n.visibility);
        if (n.color != 0) o.put("color", String.format("#%06X", n.color & 0xFFFFFF));
        text(o, "style", x.getString(Notification.EXTRA_TEMPLATE));
        text(o, "title", x.getCharSequence(Notification.EXTRA_TITLE_BIG) != null
                ? x.getCharSequence(Notification.EXTRA_TITLE_BIG) : x.getCharSequence(Notification.EXTRA_TITLE));
        text(o, "text", x.getCharSequence(Notification.EXTRA_TEXT));
        text(o, "bigText", x.getCharSequence(Notification.EXTRA_BIG_TEXT));
        text(o, "subText", x.getCharSequence(Notification.EXTRA_SUB_TEXT));
        text(o, "summaryText", x.getCharSequence(Notification.EXTRA_SUMMARY_TEXT));
        text(o, "infoText", x.getCharSequence(Notification.EXTRA_INFO_TEXT));
        CharSequence[] lines = x.getCharSequenceArray(Notification.EXTRA_TEXT_LINES);
        if (lines != null) {
            JSONArray a = new JSONArray();
            for (CharSequence line : lines) a.put(String.valueOf(line));
            o.put("lines", a);
        }
        Parcelable[] msgs = x.getParcelableArray(Notification.EXTRA_MESSAGES, Parcelable.class);
        if (msgs != null) {
            JSONArray a = new JSONArray();
            for (Notification.MessagingStyle.Message m : Notification.MessagingStyle.Message.getMessagesFromBundleArray(msgs)) {
                JSONObject j = new JSONObject().put("time", m.getTimestamp());
                text(j, "text", m.getText());
                if (m.getSenderPerson() != null) text(j, "sender", m.getSenderPerson().getName());
                a.put(j);
            }
            o.put("messages", a);
            text(o, "conversationTitle", x.getCharSequence(Notification.EXTRA_CONVERSATION_TITLE));
        }
        int max = x.getInt(Notification.EXTRA_PROGRESS_MAX, 0);
        boolean indeterminate = x.getBoolean(Notification.EXTRA_PROGRESS_INDETERMINATE);
        if (max > 0 || indeterminate) {
            o.put("progress", new JSONObject().put("max", max).put("current", x.getInt(Notification.EXTRA_PROGRESS))
                    .put("indeterminate", indeterminate));
        }
        o.put("hasContentIntent", n.contentIntent != null);
        o.put("hasLargeIcon", n.getLargeIcon() != null);
        o.put("hasPicture", x.containsKey(Notification.EXTRA_PICTURE) || x.containsKey(Notification.EXTRA_PICTURE_ICON));
        o.put("customView", n.contentView != null && x.getString(Notification.EXTRA_TEMPLATE) == null
                || n.bigContentView != null && x.getString(Notification.EXTRA_TEMPLATE) == null);
        JSONArray actions = new JSONArray();
        if (n.actions != null) {
            for (int i = 0; i < n.actions.length; i++) {
                Notification.Action a = n.actions[i];
                JSONObject j = new JSONObject().put("index", i);
                text(j, "title", a.title);
                j.put("semantic", a.getSemanticAction()).put("contextual", a.isContextual());
                RemoteInput[] ins = a.getRemoteInputs();
                if (ins != null && ins.length > 0) {
                    JSONArray ri = new JSONArray();
                    for (RemoteInput in : ins) {
                        JSONObject k = new JSONObject().put("key", in.getResultKey()).put("freeForm", in.getAllowFreeFormInput());
                        text(k, "label", in.getLabel());
                        if (in.getChoices() != null) {
                            JSONArray ch = new JSONArray();
                            for (CharSequence cs : in.getChoices()) ch.put(String.valueOf(cs));
                            k.put("choices", ch);
                        }
                        ri.put(k);
                    }
                    j.put("inputs", ri);
                }
                actions.put(j);
            }
        }
        o.put("actions", actions);
        return o;
    }

    private static void emit(String event, JSONObject data) {
        App a = App.instance;
        if (a != null && a.server != null) a.server.event(event, data);
    }

    public static class Listener extends NotificationListenerService {
        @Override
        public void onListenerConnected() {
            listener = this;
            emit("notification.ready", new JSONObject());
        }

        @Override
        public void onListenerDisconnected() {
            listener = null;
        }

        @Override
        public void onNotificationPosted(StatusBarNotification s, RankingMap ranking) {
            try {
                emit("notification.posted", describe(this, s, ranking));
            } catch (Exception e) {
                Log.w(App.TAG, "notification posted: " + e);
            }
        }

        @Override
        public void onNotificationRemoved(StatusBarNotification s, RankingMap ranking, int reason) {
            try {
                emit("notification.removed", named(new JSONObject().put("key", s.getKey()).put("reason", reason), s));
            } catch (Exception e) {
                Log.w(App.TAG, "notification removed: " + e);
            }
        }
    }
}
