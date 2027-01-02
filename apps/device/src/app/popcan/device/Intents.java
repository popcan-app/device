package app.popcan.device;

import android.app.ActivityOptions;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.net.Uri;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import org.json.JSONObject;

final class Intents {
    private Intents() {}

    static JSONObject view(Context c, int display, int user, JSONObject p) throws Exception {
        String uri = Limits.text(p, "uri");
        Uri u = Uri.parse(uri);
        String scheme = u.getScheme() == null ? "" : u.getScheme().toLowerCase(Locale.ROOT);
        if (scheme.isEmpty()) throw new Server.Failure("bad_params", "uri needs a scheme");
        String action = p.has("action") ? Limits.id(p, "action") : Intent.ACTION_VIEW;
        Intent i = new Intent(action);
        if (p.has("type")) i.setDataAndType(u, Limits.id(p, "type"));
        else i.setData(u);
        if (p.has("package")) i.setPackage(Limits.id(p, "package"));
        boolean web = scheme.equals("http") || scheme.equals("https");
        if (web && action.equals(Intent.ACTION_VIEW) && (!p.has("package") || Browser.CHROMIUM.equals(i.getPackage()))) {
            JSONObject r = Browser.open(c, display, new Intent(Intent.ACTION_VIEW, u), null, p.optBoolean("newTask"));
            return r.put("component", Browser.WINDOW.flattenToShortString());
        }
        ResolveInfo r = resolve(Profiles.pm(c, user), i, user);
        if (r == null || r.activityInfo == null) throw new Server.Failure("not_found", "no activity handles " + action + " for " + scheme + ":" + (user != 0 ? " in user " + user : ""));
        ComponentName target = new ComponentName(r.activityInfo.packageName, r.activityInfo.name);
        Agents.app(r.activityInfo.packageName);
        i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        if (p.optBoolean("newTask")) i.addFlags(Intent.FLAG_ACTIVITY_MULTIPLE_TASK | Intent.FLAG_ACTIVITY_NEW_DOCUMENT);
        Browser.sawApp(r.activityInfo.packageName, display);
        Starts.watch(c, target, user, display);
        try {
            Displays.startForUser(c, i, ActivityOptions.makeBasic().setLaunchDisplayId(display).toBundle(), user);
        } catch (java.lang.reflect.InvocationTargetException e) {
            throw new Server.Failure("rejected", String.valueOf(e.getCause()));
        } catch (RuntimeException e) {
            throw new Server.Failure("rejected", e.toString());
        }
        JSONObject out = new JSONObject().put("component", target.flattenToShortString()).put("chooser", "android".equals(target.getPackageName()));
        return user == 0 ? out : out.put("user", user);
    }

    private static ResolveInfo resolve(PackageManager pm, Intent i, int user) {
        ResolveInfo best = pm.resolveActivity(i, PackageManager.MATCH_DEFAULT_ONLY);
        if (user == 0 || best == null) return best;
        List<ResolveInfo> own = new ArrayList<>(pm.queryIntentActivities(i, PackageManager.MATCH_DEFAULT_ONLY));
        own.removeIf(Intents::leaves);
        if (own.isEmpty()) return null;
        boolean chooser = best.activityInfo != null && "android".equals(best.activityInfo.packageName) && !leaves(best);
        if (chooser && own.size() > 1) return best;
        ResolveInfo r = chooser || leaves(best) ? own.get(0) : best;
        i.setComponent(new ComponentName(r.activityInfo.packageName, r.activityInfo.name));
        return r;
    }

    static boolean leaves(ResolveInfo r) {
        return r.activityInfo != null && r.activityInfo.name.startsWith("com.android.internal.app.ForwardIntentTo");
    }
}
