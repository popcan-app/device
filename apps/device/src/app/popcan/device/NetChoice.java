package app.popcan.device;

import java.util.List;
import java.util.Set;

final class NetChoice {
    static final String DIRECT = "direct";

    final String route;
    final Boolean mitm;
    final long mitmUntil;
    final Boolean dns;
    final String decrypt;

    NetChoice(String route, Boolean mitm, long mitmUntil, Boolean dns, String decrypt) {
        this.route = route;
        this.mitm = mitm;
        this.mitmUntil = mitmUntil;
        this.dns = dns;
        this.decrypt = decrypt;
    }

    static int userOf(String key) {
        int colon = key.indexOf(':');
        if (colon < 1 || !key.substring(0, colon).chars().allMatch(c -> c >= '0' && c <= '9')) return 0;
        return Integer.parseInt(key.substring(0, colon));
    }

    /** Whether nobody can use the choice stored under key any more; without users, which are then unknown, it stays. */
    static boolean orphaned(String key, Set<Integer> users) {
        int user = userOf(key);
        return user != 0 && users != null && !users.contains(user);
    }

    static NetChoice strictest(NetChoice shared, List<NetChoice> members, NetChoice defaults) {
        String route = null;
        Boolean mitm = null;
        long until = 0;
        Boolean dns = null;
        String decrypt = null;
        for (int i = shared == null ? 0 : -1; i < members.size(); i++) {
            NetChoice c = i < 0 ? shared : members.get(i);
            boolean follows = i >= 0 && shared != null;
            if (c == null && follows) continue;
            NetChoice d = follows ? NONE : defaults;
            String r = c != null && c.route != null ? c.route : d.route;
            if (r != null && (route == null || route.equals(DIRECT))) route = r;
            Boolean m = c != null && c.mitm != null ? c.mitm : d.mitm;
            long u = c != null && c.mitm != null ? c.mitmUntil : 0;
            if (m != null) {
                if (mitm == null || m && !mitm) until = u;
                else if (m) until = until == 0 || u == 0 ? 0 : Math.max(until, u);
                mitm = m || mitm != null && mitm;
            }
            Boolean n = c != null && c.dns != null ? c.dns : d.dns;
            if (n != null) dns = n || dns != null && dns;
            String e = c != null && c.decrypt != null ? c.decrypt : d.decrypt;
            if (e != null && (decrypt == null || e.equals("always"))) decrypt = e;
        }
        return new NetChoice(route, mitm, until, dns, decrypt);
    }

    private static final NetChoice NONE = new NetChoice(null, null, 0, null, null);
}
