package app.popcan.device;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;

final class StoreReply {
    static final int MAX_BYTES = 524288;
    static final int MAX_APPS = 50;
    static final int MAX_PAGE = 4096;
    static final int MAX_FILES = 128;
    static final long MAX_FILE = 4L << 30;
    static final long MAX_TOTAL = 8L << 30;
    private static final int MAX_PACKAGE = 223;
    private static final int MAX_ACCOUNT = 254;
    private static final int MAX_LINKS = 16;
    private static final int MAX_URL = 2048;
    static final int MAX_REVIEWS = 20;
    static final int MAX_LINK = 1024;
    private static final int MAX_PERMISSIONS = 200;
    private static final int MAX_DATA_ITEMS = 64;
    private static final int MAX_METHODS = 64;

    static final Set<String> MODES = Set.of("none", "anonymous", "microg", "manual");
    private static final Set<String> SIGN_IN = Set.of("idle", "open", "exchanging", "done", "failed");
    private static final Set<String> RUNNING = Set.of("queued", "resolving", "downloading");
    private static final Set<String> CODES = Set.of("busy", "timeout", "mode_required", "account_required", "account_unknown",
            "consent_required", "sign_in_required", "sign_in_failed", "not_found", "not_supported", "not_owned", "rate_limited",
            "network", "upstream", "integrity", "too_large", "storage", "cancelled");

    static final class Refused extends Exception {
        final String code;

        Refused(String code) {
            super("the store answered " + code);
            this.code = code;
        }
    }

    static final class File {
        int index;
        String kind;
        String name;
        long size;
        String sha256;
        String sha1;
    }

    static final class Download {
        String id;
        String pkg;
        long versionCode;
        String state;
        long received;
        long total;
        String error;
        final List<File> files = new ArrayList<>();

        boolean running() {
            return RUNNING.contains(state);
        }
    }

    private StoreReply() {}

    static Map<String, Object> result(byte[] utf8, String id) throws StoreJson.Bad, Refused {
        Map<String, Object> m = StoreJson.object(utf8, MAX_BYTES);
        if (!Long.valueOf(1).equals(m.get("v"))) throw new StoreJson.Bad("another protocol version");
        if (m.get("error") != null) throw new Refused(code(map(m.get("error")).get("code")));
        if (!id.equals(m.get("id"))) throw new StoreJson.Bad("an answer to another request");
        return map(m.get("result"));
    }

    static String code(Object o) {
        if ("unknown_download".equals(o)) return "aborted";
        return o instanceof String && CODES.contains(o) ? (String) o : "internal";
    }

    static Map<String, Object> status(Map<String, Object> in) throws StoreJson.Bad {
        Map<String, Object> out = new LinkedHashMap<>();
        out.put("mode", oneOf(in.get("mode"), MODES));
        if (in.get("account") != null) out.put("account", account(in.get("account")));
        List<Object> accounts = new ArrayList<>();
        for (Object a : list(in.get("accounts"), MAX_LINKS)) accounts.add(account(a));
        out.put("accounts", accounts);
        Map<String, Object> from = map(in.get("signIn")), signIn = new LinkedHashMap<>();
        signIn.put("state", oneOf(from.get("state"), SIGN_IN));
        if ("failed".equals(from.get("state"))) signIn.put("error", code(from.get("error")));
        out.put("signIn", signIn);
        return out;
    }

    static String action(Map<String, Object> in) throws StoreJson.Bad {
        Object a = in.get("action");
        return a == null ? null : oneOf(a, Set.of("consent", "sign_in"));
    }

    static Map<String, Object> search(Map<String, Object> in) throws StoreJson.Bad {
        Map<String, Object> out = new LinkedHashMap<>();
        out.put("apps", apps(in, null, false));
        next(in, out);
        return out;
    }

    private static void next(Map<String, Object> in, Map<String, Object> out) throws StoreJson.Bad {
        Object next = in.get("next");
        if (next == null) return;
        if (!(next instanceof String) || ((String) next).isEmpty() || ((String) next).length() > MAX_PAGE) throw new StoreJson.Bad("next");
        out.put("next", next);
    }

    static Set<String> methods(Map<String, Object> in) throws StoreJson.Bad {
        Set<String> out = new HashSet<>();
        for (Object m : optional(in.get("methods"), MAX_METHODS)) {
            if (!(m instanceof String) || ((String) m).length() > 64) throw new StoreJson.Bad("a method");
            out.add((String) m);
        }
        return out;
    }

    static Map<String, Object> reviews(Map<String, Object> in) throws StoreJson.Bad {
        Map<String, Object> out = new LinkedHashMap<>();
        List<Object> reviews = new ArrayList<>();
        for (Object o : list(in.get("reviews"), MAX_REVIEWS)) {
            Map<String, Object> from = map(o), r = new LinkedHashMap<>();
            long stars = count(from.get("stars"));
            if (stars < 1 || stars > 5) throw new StoreJson.Bad("a review's stars");
            r.put("stars", stars);
            some(from, r, "author", 120);
            number(from, r, "time");
            lines(from, r, "text", 2000);
            some(from, r, "version", 120);
            number(from, r, "helpful");
            if (from.get("reply") != null) {
                Map<String, Object> reply = map(from.get("reply")), answer = new LinkedHashMap<>();
                lines(reply, answer, "text", 2000);
                number(reply, answer, "time");
                if (answer.containsKey("text")) r.put("reply", answer);
            }
            reviews.add(r);
        }
        out.put("reviews", reviews);
        next(in, out);
        return out;
    }

    static Map<String, Object> details(Map<String, Object> in, List<String> asked) throws StoreJson.Bad {
        Map<String, Object> out = new LinkedHashMap<>();
        List<Object> apps = apps(in, new HashSet<>(asked), true);
        Set<Object> found = new HashSet<>();
        for (Object a : apps) found.add(map(a).get("package"));
        List<Object> missing = new ArrayList<>();
        for (String pkg : asked) if (!found.contains(pkg) && !missing.contains(pkg)) missing.add(pkg);
        out.put("apps", apps);
        out.put("missing", missing);
        return out;
    }

    private static List<Object> apps(Map<String, Object> in, Set<String> asked, boolean details) throws StoreJson.Bad {
        List<Object> out = new ArrayList<>();
        Set<Object> seen = new HashSet<>();
        for (Object o : list(in.get("apps"), MAX_APPS)) {
            Map<String, Object> a = app(map(o), details);
            if (asked != null && !asked.contains(a.get("package"))) throw new StoreJson.Bad("an app nobody asked for");
            if (seen.add(a.get("package"))) out.add(a);
        }
        return out;
    }

    private static Map<String, Object> app(Map<String, Object> in, boolean details) throws StoreJson.Bad {
        Map<String, Object> out = new LinkedHashMap<>();
        out.put("package", pkg(in.get("package")));
        out.put("name", line(in.get("name"), 120));
        out.put("developer", line(in.get("developer"), 120));
        out.put("icon", image(in.get("icon")));
        out.put("rating", in.get("rating") instanceof Number ? Math.max(0, Math.min(5, ((Number) in.get("rating")).doubleValue())) : 0.0);
        out.put("ratings", count(in.get("ratings")));
        out.put("free", Boolean.TRUE.equals(in.get("free")));
        out.put("price", line(in.get("price"), 64));
        out.put("available", Boolean.TRUE.equals(in.get("available")));
        out.put("restriction", line(in.get("restriction"), 64));
        out.put("versionCode", count(in.get("versionCode")));
        out.put("versionName", line(in.get("versionName"), 120));
        out.put("size", count(in.get("size")));
        out.put("updated", line(in.get("updated"), 120));
        out.put("category", line(in.get("category"), 120));
        out.put("summary", line(in.get("summary"), 500));
        some(in, out, "downloads", 32);
        number(in, out, "downloadCount");
        if (!details) return out;
        List<Object> certs = new ArrayList<>();
        for (Object c : optional(in.get("certSha256"), MAX_LINKS)) certs.add(hex(c, 64));
        out.put("certSha256", certs);
        List<Object> libraries = new ArrayList<>();
        for (Object l : optional(in.get("libraries"), MAX_LINKS)) {
            Map<String, Object> from = map(l), lib = new LinkedHashMap<>();
            lib.put("package", pkg(from.get("package")));
            lib.put("versionCode", count(from.get("versionCode")));
            libraries.add(lib);
        }
        out.put("libraries", libraries);
        if (in.get("description") != null) out.put("description", text(in.get("description"), 8000));
        if (in.get("changes") != null) out.put("changes", text(in.get("changes"), 2000));
        if (in.get("screenshots") != null) {
            List<Object> shots = new ArrayList<>();
            for (Object s : list(in.get("screenshots"), MAX_LINKS)) if (!image(s).isEmpty()) shots.add(image(s));
            out.put("screenshots", shots);
        }
        page(in, out);
        return out;
    }

    private static void page(Map<String, Object> in, Map<String, Object> out) throws StoreJson.Bad {
        if (in.get("ads") != null) out.put("ads", bool(in.get("ads")));
        some(in, out, "inAppPurchases", 120);
        if (in.get("ageRating") != null) {
            Map<String, Object> from = map(in.get("ageRating")), age = new LinkedHashMap<>();
            some(from, age, "title", 120);
            some(from, age, "reason", 500);
            some(from, age, "description", 500);
            if (!age.isEmpty()) out.put("ageRating", age);
        }
        if (in.get("stars") != null) {
            List<Object> stars = new ArrayList<>();
            for (Object n : list(in.get("stars"), 5)) stars.add(count(n));
            if (stars.size() != 5) throw new StoreJson.Bad("not five numbers of stars");
            out.put("stars", stars);
        }
        if (in.get("contact") != null) {
            Map<String, Object> from = map(in.get("contact")), contact = new LinkedHashMap<>();
            some(from, contact, "email", MAX_ACCOUNT);
            link(from, contact, "website");
            lines(from, contact, "address", 500);
            some(from, contact, "phone", 40);
            if (!contact.isEmpty()) out.put("contact", contact);
        }
        link(in, out, "privacyPolicy");
        if (in.get("permissions") != null) {
            List<Object> names = new ArrayList<>();
            for (Object o : list(in.get("permissions"), MAX_PERMISSIONS)) {
                String name = line(o, 255);
                if (!name.isEmpty()) names.add(name);
            }
            out.put("permissions", names);
        }
        if (in.get("dataSafety") != null) out.put("dataSafety", dataSafety(map(in.get("dataSafety"))));
    }

    private static Map<String, Object> dataSafety(Map<String, Object> in) throws StoreJson.Bad {
        Map<String, Object> out = new LinkedHashMap<>();
        for (String key : new String[] {"shared", "collected"}) {
            if (in.get(key) == null) continue;
            Map<String, Object> from = map(in.get(key)), section = new LinkedHashMap<>();
            some(from, section, "title", 120);
            lines(from, section, "description", 500);
            List<Object> items = new ArrayList<>();
            for (Object o : optional(from.get("items"), MAX_DATA_ITEMS)) {
                Map<String, Object> i = map(o), item = new LinkedHashMap<>();
                some(i, item, "category", 120);
                some(i, item, "name", 120);
                some(i, item, "purpose", 300);
                item.put("optional", i.get("optional") != null && bool(i.get("optional")));
                items.add(item);
            }
            section.put("items", items);
            out.put(key, section);
        }
        if (in.get("security") != null) {
            List<Object> security = new ArrayList<>();
            for (Object o : list(in.get("security"), MAX_LINKS)) {
                Map<String, Object> from = map(o), entry = new LinkedHashMap<>();
                some(from, entry, "title", 120);
                lines(from, entry, "description", 500);
                security.add(entry);
            }
            out.put("security", security);
        }
        link(in, out, "accountDeletion");
        link(in, out, "dataDeletion");
        return out;
    }

    static Download download(Map<String, Object> in, String pkg, long versionCode) throws StoreJson.Bad {
        Download d = new Download();
        d.id = hex(in.get("download"), 32);
        d.pkg = pkg(in.get("package"));
        d.versionCode = count(in.get("versionCode"));
        if (!d.pkg.equals(pkg) || d.versionCode != versionCode) throw new StoreJson.Bad("another app's download");
        d.state = oneOf(in.get("state"), Set.of("queued", "resolving", "downloading", "ready", "failed", "cancelled"));
        d.received = count(in.get("received"));
        d.total = count(in.get("total"));
        if (d.state.equals("failed")) d.error = code(in.get("error"));
        long sum = 0;
        Set<Object> indexes = new HashSet<>(), names = new HashSet<>();
        for (Object o : optional(in.get("files"), MAX_FILES)) {
            File f = file(map(o), pkg);
            if (f.kind.equals("base") != d.files.isEmpty()) throw new StoreJson.Bad("the base APK must come once and first");
            if (!indexes.add(f.index) || f.kind.equals("obb") && !names.add(f.name)) throw new StoreJson.Bad("a file twice");
            sum += f.size;
            if (sum > MAX_TOTAL) throw new StoreJson.Bad("over " + MAX_TOTAL + " bytes");
            d.files.add(f);
        }
        return d;
    }

    private static File file(Map<String, Object> in, String pkg) throws StoreJson.Bad {
        File f = new File();
        long index = count(in.get("file"));
        if (index > Integer.MAX_VALUE) throw new StoreJson.Bad("file");
        f.index = (int) index;
        f.kind = oneOf(in.get("kind"), Set.of("base", "split", "obb"));
        f.size = count(in.get("size"));
        if (f.size < 1 || f.size > MAX_FILE) throw new StoreJson.Bad("a file's size");
        if (in.get("sha256") != null) f.sha256 = hex(in.get("sha256"), 64);
        if (!f.kind.equals("obb")) {
            if (f.sha256 == null) throw new StoreJson.Bad("an APK without a hash");
            return f;
        }
        if (in.get("sha1") != null) f.sha1 = hex(in.get("sha1"), 40);
        if (f.sha256 == null && f.sha1 == null) throw new StoreJson.Bad("a file without a hash");
        if (!(in.get("name") instanceof String) || !obb((String) in.get("name"), pkg)) throw new StoreJson.Bad("an expansion file's name");
        f.name = (String) in.get("name");
        return f;
    }

    static boolean obb(String name, String pkg) {
        String rest = name.startsWith("main.") ? name.substring(5) : name.startsWith("patch.") ? name.substring(6) : "";
        String tail = "." + pkg + ".obb";
        if (!rest.endsWith(tail)) return false;
        String n = rest.substring(0, rest.length() - tail.length());
        if (n.isEmpty() || n.length() > 10) return false;
        for (int i = 0; i < n.length(); i++) if (n.charAt(i) < '0' || n.charAt(i) > '9') return false;
        return true;
    }

    static boolean isPackage(String s) {
        if (s.length() < 3 || s.length() > MAX_PACKAGE) return false;
        boolean first = true;
        int dots = 0;
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            boolean letter = c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z';
            if (first) {
                if (!letter) return false;
                first = false;
            } else if (c == '.') {
                first = true;
                dots++;
            } else if (!letter && c != '_' && (c < '0' || c > '9')) {
                return false;
            }
        }
        return !first && dots > 0;
    }

    @SuppressWarnings("unchecked")
    static Map<String, Object> map(Object o) throws StoreJson.Bad {
        if (!(o instanceof Map)) throw new StoreJson.Bad("not an object");
        return (Map<String, Object>) o;
    }

    private static List<?> list(Object o, int max) throws StoreJson.Bad {
        if (!(o instanceof List)) throw new StoreJson.Bad("not a list");
        if (((List<?>) o).size() > max) throw new StoreJson.Bad("over " + max + " items");
        return (List<?>) o;
    }

    private static List<?> optional(Object o, int max) throws StoreJson.Bad {
        return o == null ? List.of() : list(o, max);
    }

    private static String pkg(Object o) throws StoreJson.Bad {
        if (!(o instanceof String) || !isPackage((String) o)) throw new StoreJson.Bad("a package name");
        return (String) o;
    }

    private static String account(Object o) throws StoreJson.Bad {
        if (!(o instanceof String) || ((String) o).isEmpty() || ((String) o).length() > MAX_ACCOUNT || !line(o, MAX_ACCOUNT).equals(o)) {
            throw new StoreJson.Bad("an account");
        }
        return (String) o;
    }

    private static String oneOf(Object o, Set<String> words) throws StoreJson.Bad {
        if (!(o instanceof String) || !words.contains(o)) throw new StoreJson.Bad("an unknown word");
        return (String) o;
    }

    private static long count(Object o) throws StoreJson.Bad {
        if (o == null) return 0;
        if (!(o instanceof Long) || (Long) o < 0) throw new StoreJson.Bad("a number");
        return (Long) o;
    }

    static boolean isHex(String s, int length) {
        if (s.length() != length) return false;
        for (int i = 0; i < length; i++) if (StoreJson.hex(s.charAt(i)) < 0 || s.charAt(i) >= 'A' && s.charAt(i) <= 'F') return false;
        return true;
    }

    private static String hex(Object o, int length) throws StoreJson.Bad {
        if (!(o instanceof String) || !isHex((String) o, length)) throw new StoreJson.Bad("not " + length + " hex digits");
        return (String) o;
    }

    private static String image(Object o) {
        if (!(o instanceof String)) return "";
        String s = (String) o;
        if (!s.startsWith("https://") || s.length() > MAX_URL) return "";
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            if (c <= ' ' || c >= 127 || c == '"' || c == '<' || c == '>' || c == '\\') return "";
        }
        return s;
    }

    static String link(Object o) {
        if (!(o instanceof String)) return "";
        String s = (String) o;
        int host = s.startsWith("https://") ? 8 : s.startsWith("http://") ? 7 : 0;
        if (host == 0 || s.length() == host || s.length() > MAX_LINK) return "";
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            if (c <= ' ' || c >= 127 || c == '"' || c == '<' || c == '>' || c == '\\') return "";
        }
        return s;
    }

    private static void link(Map<String, Object> in, Map<String, Object> out, String key) {
        String s = link(in.get(key));
        if (!s.isEmpty()) out.put(key, s);
    }

    private static void some(Map<String, Object> in, Map<String, Object> out, String key, int max) {
        String s = line(in.get(key), max);
        if (!s.isEmpty()) out.put(key, s);
    }

    private static void lines(Map<String, Object> in, Map<String, Object> out, String key, int max) {
        String s = text(in.get(key), max);
        if (!s.isEmpty()) out.put(key, s);
    }

    private static void number(Map<String, Object> in, Map<String, Object> out, String key) throws StoreJson.Bad {
        if (in.get(key) != null) out.put(key, count(in.get(key)));
    }

    private static boolean bool(Object o) throws StoreJson.Bad {
        if (!(o instanceof Boolean)) throw new StoreJson.Bad("not true or false");
        return (Boolean) o;
    }

    private static String line(Object o, int max) {
        return clean(o, max, false);
    }

    private static String text(Object o, int max) {
        return clean(o, max, true);
    }

    private static String clean(Object o, int max, boolean lines) {
        if (!(o instanceof String)) return "";
        String s = (String) o;
        StringBuilder b = new StringBuilder(Math.min(s.length(), max));
        for (int i = 0; i < s.length() && b.length() < max; i++) {
            char c = s.charAt(i);
            if (Character.isHighSurrogate(c) && i + 1 < s.length() && Character.isLowSurrogate(s.charAt(i + 1))) {
                if (b.length() + 2 > max) break;
                b.append(c).append(s.charAt(++i));
            } else if (Character.isSurrogate(c)) {
                b.append('�');
            } else if (c == '\n' && lines || !Character.isISOControl(c)) {
                b.append(c);
            }
        }
        return b.toString();
    }
}
