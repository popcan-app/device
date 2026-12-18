package app.popcan.device;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Set;

public final class GrantsTest {
    private static int failures;

    private static void check(String what, Object got, Object want) {
        if (!got.equals(want)) {
            failures++;
            System.out.println("FAIL " + what + ": got " + got + ", want " + want);
        }
    }

    private static Grants.Perm perm(String name, String state) {
        String f = " " + state + " ";
        Grants.Perm p = new Grants.Perm("android.permission." + name);
        p.runtime = !f.contains(" special ");
        p.granted = f.contains(" granted ");
        p.userSet = f.contains(" userSet ");
        p.userFixed = f.contains(" userFixed ");
        p.fixed = f.contains(" fixed ");
        p.review = f.contains(" review ");
        p.oneTime = f.contains(" oneTime ");
        return p;
    }

    private static List<String> names(List<String> perms) {
        List<String> out = new ArrayList<>();
        for (String s : perms) out.add(s.substring(s.lastIndexOf('.') + 1));
        return out;
    }

    private static List<String> skipped(Grants.Plan plan) {
        List<String> out = new ArrayList<>();
        for (String[] s : plan.skipped) out.add(s[0].substring(s[0].lastIndexOf('.') + 1) + ":" + s[1]);
        return out;
    }

    private static void users() {
        Grants.Policy p = new Grants.Policy();
        p.choose(0, "a.b", "camera", "deny");
        check("a profile of a server that knows no users: no automatic grant of what the main user chose", p.excluded(10, "a.b"), Map.of("camera", "deny"));
        check("but no choice of its own", p.choices(10, "a.b"), Map.of());
        p.choose(10, "a.b", "contacts", "allow");
        p.chooseAccess(10, "a.b", Map.of("exactAlarm", "true"));
        check("the main user keeps their choice", p.choices(0, "a.b"), Map.of("camera", "deny"));
        check("the profile has its own", p.choices(10, "a.b"), Map.of("contacts", "allow"));
        check("nothing of the main user in it", p.excluded(10, "a.b"), Map.of("contacts", "allow"));
        check("nothing in another profile", p.excluded(11, "a.b"), Map.of());
        check("access of the main user", p.access(0, "a.b"), Map.of());
        check("access of the profile", p.access(10, "a.b"), Map.of("exactAlarm", "true"));
        check("access of another profile", p.access(11, "a.b"), Map.of());
        check("the install policy keeps the users", Grants.Policy.unconfigured().forInstall().separate, false);

        Grants.Policy old = new Grants.Policy();
        old.keep(p, false, false, true);
        check("a policy without users keeps the profiles' choices", old.choices(10, "a.b"), Map.of("contacts", "allow"));
        check("and they stay separate", old.excluded(11, "a.b"), Map.of());
        check("its apps replace the main user's", old.choices(0, "a.b"), Map.of());
        Grants.Policy now = new Grants.Policy();
        now.separate = true;
        now.keep(p, true, true, false);
        check("a policy with users replaces them", now.choices(10, "a.b"), Map.of());
        check("and keeps the main user's", now.choices(0, "a.b"), Map.of("camera", "deny"));

        check("forget what nobody chose", p.forget(11, "a.b", "contacts"), false);
        check("the main user's choice is not the profile's to forget", p.forget(10, "a.b", "camera"), false);
        check("forget", p.forget(10, "a.b", "contacts"), true);
        check("access stays", p.access(10, "a.b"), Map.of("exactAlarm", "true"));
        check("the main user's stays", p.choices(0, "a.b"), Map.of("camera", "deny"));
        check("forget the main user's", p.forget(0, "a.b", "camera") && p.choices.isEmpty(), true);
    }

    public static void main(String[] args) {
        Grants.Policy all = new Grants.Policy();
        Grants.Policy off = new Grants.Policy();
        off.on = false;
        Grants.Policy none = Grants.Policy.unconfigured();
        Grants.Policy noSms = new Grants.Policy();
        noSms.exclude.add("sms");
        List<Grants.Perm> mixed = List.of(perm("ACCESS_BACKGROUND_LOCATION", ""), perm("ACCESS_FINE_LOCATION", ""), perm("CAMERA", ""),
                perm("READ_SMS", ""), perm("WRITE_SECURE_SETTINGS", "special"), perm("SYSTEM_ALERT_WINDOW", "special"),
                perm("INTERNET", "special"), perm("ACTIVITY_RECOGNITION", ""), perm("BODY_SENSORS", ""));

        Object[][] cases = {
            {"all: runtime ones, background last", all, false, Map.of(), mixed,
                List.of("ACCESS_FINE_LOCATION", "CAMERA", "READ_SMS", "ACTIVITY_RECOGNITION", "BODY_SENSORS", "ACCESS_BACKGROUND_LOCATION"), List.of()},
            {"off: nothing", off, false, Map.of(), mixed, List.of(), List.of()},
            {"not configured: nothing", none, false, Map.of(), mixed, List.of(), List.of()},
            {"not configured, at install: runtime ones", none.forInstall(), false, Map.of(), List.of(perm("CAMERA", ""), perm("WRITE_SECURE_SETTINGS", "special")),
                List.of("CAMERA"), List.of()},
            {"held: nothing", all, true, Map.of(), mixed, List.of(), List.of()},
            {"excluded group", noSms, false, Map.of(), List.of(perm("READ_SMS", ""), perm("CAMERA", "")), List.of("CAMERA"), List.of()},
            {"owner's choice wins", all, false, Map.of("camera", "deny"), List.of(perm("CAMERA", ""), perm("READ_CONTACTS", "")),
                List.of("READ_CONTACTS"), List.of()},
            {"user set and fixed", all, false, Map.of(), List.of(perm("CAMERA", "userFixed"), perm("READ_CONTACTS", "userSet"), perm("RECORD_AUDIO", "fixed")),
                List.of(), List.of("CAMERA:user", "READ_CONTACTS:user", "RECORD_AUDIO:fixed")},
            {"granted: nothing more", all, false, Map.of(), List.of(perm("CAMERA", "granted"), perm("READ_CONTACTS", "granted userFixed")), List.of(), List.of()},
            {"unknown runtime permission", all, false, Map.of(), List.of(perm("SOMETHING_NEW", "")), List.of(), List.of()},
        };
        for (Object[] c : cases) {
            @SuppressWarnings("unchecked")
            Grants.Plan plan = Grants.plan((Grants.Policy) c[1], (Boolean) c[2], Set.of(), (Map<String, String>) c[3], (List<Grants.Perm>) c[4]);
            check(c[0] + " grant", names(plan.grant), c[5]);
            check(c[0] + " skipped", skipped(plan), c[6]);
        }

        Grants.Plan clear = Grants.plan(all, false, Set.of("android.permission.POST_NOTIFICATIONS"), Map.of(),
                List.of(perm("POST_NOTIFICATIONS", "granted review"), perm("CAMERA", "granted oneTime")));
        check("clear only our grants", names(clear.clear), List.of("POST_NOTIFICATIONS"));
        Grants.Plan owned = Grants.plan(all, false, Set.of("android.permission.CAMERA"), Map.of("camera", "ask"), List.of(perm("CAMERA", "granted oneTime")));
        check("owner's one-time grant stays", names(owned.clear), List.of());

        check("group of a sensor", Grants.group("android.permission.health.READ_HEART_RATE"), "sensors");
        check("no group", String.valueOf(Grants.group("android.permission.WRITE_SECURE_SETTINGS")), "null");
        check("activity is known", Grants.known("activity"), true);
        check("body is unknown", Grants.known("body"), false);

        Grants.Policy noAlarm = new Grants.Policy();
        noAlarm.special.remove(Grants.EXACT_ALARM);
        check("exact alarm", Grants.exactAlarm(all, false, true, true), true);
        check("exact alarm not requested", Grants.exactAlarm(all, false, false, true), false);
        check("exact alarm set by someone", Grants.exactAlarm(all, false, true, false), false);
        check("exact alarm off in policy", Grants.exactAlarm(noAlarm, false, true, true), false);
        check("exact alarm with mode off", Grants.exactAlarm(off, false, true, true), false);
        check("exact alarm held", Grants.exactAlarm(all, true, true, true), false);
        check("exact alarm not configured", Grants.exactAlarm(none, false, true, true), false);
        check("exact alarm not configured, at install", Grants.exactAlarm(none.forInstall(), false, true, true), true);
        check("a configured policy is kept for installs", all.forInstall() == all, true);
        check("no hibernation", Grants.noHibernation(all, false, true), true);
        check("no hibernation not configured", Grants.noHibernation(none, false, true), false);
        check("no hibernation set by someone", Grants.noHibernation(all, false, false), false);
        check("battery", Grants.battery(all, false, true, true, false, false), true);
        check("battery without notifications", Grants.battery(all, false, true, false, false, false), false);
        check("battery not requested", Grants.battery(all, false, false, true, false, false), false);
        check("battery done once", Grants.battery(all, false, true, true, false, true), false);
        check("battery already exempt", Grants.battery(all, false, true, true, true, false), false);
        users();
        if (failures > 0) {
            System.out.println(failures + " failures");
            System.exit(1);
        }
        System.out.println("GrantsTest ok");
    }
}
