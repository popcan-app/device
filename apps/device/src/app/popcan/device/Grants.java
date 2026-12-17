package app.popcan.device;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;

final class Grants {
    static final String BACKGROUND_LOCATION = "android.permission.ACCESS_BACKGROUND_LOCATION";
    static final String[][] GROUPS = {
        {"contacts", "android.permission.READ_CONTACTS", "android.permission.WRITE_CONTACTS", "android.permission.GET_ACCOUNTS"},
        {"phone", "android.permission.READ_PHONE_STATE", "android.permission.READ_PHONE_NUMBERS", "android.permission.CALL_PHONE",
            "android.permission.ANSWER_PHONE_CALLS", "com.android.voicemail.permission.ADD_VOICEMAIL", "android.permission.USE_SIP",
            "android.permission.ACCEPT_HANDOVER", "android.permission.READ_CALL_LOG", "android.permission.WRITE_CALL_LOG",
            "android.permission.PROCESS_OUTGOING_CALLS"},
        {"sms", "android.permission.SEND_SMS", "android.permission.RECEIVE_SMS", "android.permission.READ_SMS",
            "android.permission.RECEIVE_WAP_PUSH", "android.permission.RECEIVE_MMS", "android.permission.READ_CELL_BROADCASTS"},
        {"calendar", "android.permission.READ_CALENDAR", "android.permission.WRITE_CALENDAR"},
        {"camera", "android.permission.CAMERA"},
        {"mic", "android.permission.RECORD_AUDIO"},
        {"location", "android.permission.ACCESS_FINE_LOCATION", "android.permission.ACCESS_COARSE_LOCATION", BACKGROUND_LOCATION},
        {"files", "android.permission.READ_EXTERNAL_STORAGE", "android.permission.WRITE_EXTERNAL_STORAGE", "android.permission.READ_MEDIA_IMAGES",
            "android.permission.READ_MEDIA_VIDEO", "android.permission.READ_MEDIA_AUDIO", "android.permission.READ_MEDIA_VISUAL_USER_SELECTED",
            "android.permission.ACCESS_MEDIA_LOCATION"},
        {"notifications", "android.permission.POST_NOTIFICATIONS"},
        {"nearby", "android.permission.BLUETOOTH_SCAN", "android.permission.BLUETOOTH_CONNECT", "android.permission.BLUETOOTH_ADVERTISE",
            "android.permission.NEARBY_WIFI_DEVICES", "android.permission.UWB_RANGING", "android.permission.RANGING"},
        {"activity", "android.permission.ACTIVITY_RECOGNITION"},
        {"sensors", "android.permission.BODY_SENSORS", "android.permission.health.READ_HEART_RATE", "android.permission.BODY_SENSORS_BACKGROUND",
            "android.permission.health.READ_HEALTH_DATA_IN_BACKGROUND"},
    };
    static final Set<String> LATER = Set.of(BACKGROUND_LOCATION, "android.permission.BODY_SENSORS_BACKGROUND",
            "android.permission.health.READ_HEALTH_DATA_IN_BACKGROUND");
    static final String EXACT_ALARM = "exactAlarm", NO_HIBERNATION = "noHibernation", BATTERY = "battery";
    static final Set<String> SPECIAL = Set.of(EXACT_ALARM, NO_HIBERNATION, BATTERY);
    static final String USER = "user", FIXED = "fixed";

    private Grants() {}

    static String group(String perm) {
        for (String[] g : GROUPS) {
            for (int i = 1; i < g.length; i++) if (g[i].equals(perm)) return g[0];
        }
        return null;
    }

    static boolean known(String group) {
        for (String[] g : GROUPS) if (g[0].equals(group)) return true;
        return false;
    }

    static final Set<String> ACCESS = Set.of("exactAlarm", "hibernation", "fullScreen", "allFiles", "battery");

    static final class Choices {
        Map<String, Map<String, String>> groups = new TreeMap<>();
        Map<String, Map<String, String>> access = new TreeMap<>();

        boolean isEmpty() {
            return groups.isEmpty() && access.isEmpty();
        }
    }

    static final class Policy {
        String version = "";
        boolean configured = true;
        boolean on = true;
        Set<String> special = new TreeSet<>(SPECIAL);
        Set<String> exclude = new TreeSet<>();
        Map<String, Map<String, String>> choices = new TreeMap<>();
        Map<String, Map<String, String>> access = new TreeMap<>();
        boolean separate;
        Map<Integer, Choices> users = new TreeMap<>();

        static Policy unconfigured() {
            Policy p = new Policy();
            p.configured = false;
            p.on = false;
            return p;
        }

        Policy forInstall() {
            if (configured) return this;
            Policy p = new Policy();
            p.choices = choices;
            p.access = access;
            p.separate = separate;
            p.users = users;
            return p;
        }

        Map<String, String> choices(int user, String pkg) {
            Choices c = users.get(user);
            Map<String, String> m = user == 0 ? choices.get(pkg) : c == null ? null : c.groups.get(pkg);
            return m == null ? Map.of() : m;
        }

        Map<String, String> access(int user, String pkg) {
            Choices c = users.get(user);
            Map<String, String> m = user == 0 ? access.get(pkg) : c == null ? null : c.access.get(pkg);
            return m == null ? Map.of() : m;
        }

        Map<String, String> excluded(int user, String pkg) {
            return choices(separate ? user : 0, pkg);
        }

        void choose(int user, String pkg, String group, String level) {
            of(user).groups.computeIfAbsent(pkg, k -> new TreeMap<>()).put(group, level);
        }

        void chooseAccess(int user, String pkg, Map<String, String> chosen) {
            of(user).access.computeIfAbsent(pkg, k -> new TreeMap<>()).putAll(chosen);
        }

        boolean forget(int user, String pkg, String group) {
            Map<String, Map<String, String>> all = user == 0 ? choices : users.containsKey(user) ? users.get(user).groups : Map.of();
            Map<String, String> m = all.get(pkg);
            if (m == null || m.remove(group) == null) return false;
            if (m.isEmpty()) all.remove(pkg);
            if (user != 0 && users.get(user).isEmpty()) users.remove(user);
            return true;
        }

        private Choices of(int user) {
            if (user != 0) {
                separate = true;
                return users.computeIfAbsent(user, k -> new Choices());
            }
            Choices c = new Choices();
            c.groups = choices;
            c.access = access;
            return c;
        }

        void keep(Policy old, boolean apps, boolean special, boolean profiles) {
            if (apps) choices = old.choices;
            if (special) access = old.access;
            if (!profiles) return;
            separate = old.separate;
            users = old.users;
        }

        boolean special(String name) {
            return on && special.contains(name);
        }
    }

    static final class Perm {
        final String name;
        boolean runtime, granted, userSet, userFixed, fixed, review, oneTime;

        Perm(String name) {
            this.name = name;
        }
    }

    static final class Plan {
        final List<String> grant = new ArrayList<>();
        final List<String> clear = new ArrayList<>();
        final List<String[]> skipped = new ArrayList<>();
    }

    static Plan plan(Policy p, boolean held, Set<String> ours, Map<String, String> choices, List<Perm> requested) {
        Plan out = new Plan();
        List<String> later = new ArrayList<>();
        for (Perm perm : requested) {
            String g = group(perm.name);
            if (g == null || !perm.runtime || choices.containsKey(g)) continue;
            if (perm.granted) {
                if ((perm.review || perm.oneTime) && ours.contains(perm.name)) out.clear.add(perm.name);
                continue;
            }
            if (!p.on || held || p.exclude.contains(g)) continue;
            if (perm.fixed) {
                out.skipped.add(new String[] {perm.name, FIXED});
            } else if (perm.userSet || perm.userFixed) {
                out.skipped.add(new String[] {perm.name, USER});
            } else if (LATER.contains(perm.name)) {
                later.add(perm.name);
            } else {
                out.grant.add(perm.name);
            }
        }
        out.grant.addAll(later);
        return out;
    }

    static boolean exactAlarm(Policy p, boolean held, boolean requested, boolean opDefault) {
        return !held && p.special(EXACT_ALARM) && requested && opDefault;
    }

    static boolean noHibernation(Policy p, boolean held, boolean opDefault) {
        return !held && p.special(NO_HIBERNATION) && opDefault;
    }

    static boolean battery(Policy p, boolean held, boolean requested, boolean notifications, boolean exempt, boolean done) {
        return !held && p.special(BATTERY) && requested && notifications && !exempt && !done;
    }
}
