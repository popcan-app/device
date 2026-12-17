package app.popcan.device;

import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Random;

public final class StoreReplyFuzz {
    private static final String PKG = StoreReplyTest.PKG;

    private interface Target {
        void run(byte[] b) throws Exception;
    }

    public static void main(String[] args) throws Exception {
        int runs = args.length > 0 ? Integer.parseInt(args[0]) : 100000;
        long seed = args.length > 1 ? Long.parseLong(args[1]) : 1;
        String app = "{\"package\":\"" + PKG + "\",\"name\":\"N\\u0041\",\"rating\":4.5,\"versionCode\":12,\"size\":5,\"certSha256\":[\"" + StoreReplyTest.SHA256
                + "\"],\"libraries\":[{\"package\":\"com.example.lib\",\"versionCode\":3}],\"screenshots\":[\"https://example.com/a\"]}";
        String status = "{\"mode\":\"microg\",\"account\":\"a@example.com\",\"accounts\":[\"a@example.com\"],\"signIn\":{\"state\":\"failed\",\"error\":\"network\"}}";
        fuzz("json", runs, seed, b -> {
            Map<String, Object> m = StoreJson.object(b, StoreReply.MAX_BYTES);
            if (depth(m) > StoreJson.MAX_DEPTH) throw new AssertionError("too deep");
        }, "{\"a\":[1,-2.5e3,true,null,{\"b\":\"\\ud83d\\ude00\"}]}", app, status);
        fuzz("result", runs, seed, b -> StoreReply.result(b, "r"), "{\"v\":1,\"id\":\"r\",\"result\":{}}", "{\"v\":1,\"id\":null,\"error\":{\"code\":\"busy\"}}");
        fuzz("status", runs, seed, b -> {
            Map<String, Object> s = StoreReply.status(StoreJson.object(b, StoreReply.MAX_BYTES));
            if (!StoreReply.MODES.contains(s.get("mode")) || ((List<?>) s.get("accounts")).size() > 16) throw new AssertionError("status " + s);
        }, status);
        fuzz("action", runs, seed, b -> StoreReply.action(StoreJson.object(b, StoreReply.MAX_BYTES)), "{\"action\":\"sign_in\"}", "{\"action\":null}");
        fuzz("search", runs, seed, b -> apps(StoreReply.search(StoreJson.object(b, StoreReply.MAX_BYTES))), "{\"apps\":[" + app + "],\"next\":\"n\"}");
        fuzz("details", runs, seed, b -> apps(StoreReply.details(StoreJson.object(b, StoreReply.MAX_BYTES), List.of(PKG))), "{\"apps\":[" + app + "],\"missing\":[]}");
        String page = "{\"package\":\"" + PKG + "\"," + StoreReplyTest.PAGE + "}";
        fuzz("page", runs, seed, b -> page(StoreReply.details(StoreJson.object(b, StoreReply.MAX_BYTES), List.of(PKG))), "{\"apps\":[" + page + "]}");
        fuzz("reviews", runs, seed, b -> {
            Map<String, Object> r = StoreReply.reviews(StoreJson.object(b, StoreReply.MAX_BYTES));
            if (((List<?>) r.get("reviews")).size() > StoreReply.MAX_REVIEWS) throw new AssertionError("too many reviews");
            for (Object o : (List<?>) r.get("reviews")) {
                Map<?, ?> v = (Map<?, ?>) o;
                long stars = (Long) v.get("stars");
                if (stars < 1 || stars > 5 || v.get("time") != null && (Long) v.get("time") < 0 || v.get("text") != null && ((String) v.get("text")).length() > 2000) throw new AssertionError("review " + v);
            }
        }, StoreReplyTest.REVIEWS, "{\"reviews\":[],\"next\":null}");
        fuzz("methods", runs, seed, b -> StoreReply.methods(StoreJson.object(b, StoreReply.MAX_BYTES)), "{\"protocol\":1,\"versionCode\":2,\"methods\":[\"hello\",\"reviews\"],\"limits\":{\"calls\":4}}");
        fuzz("download", runs, seed, b -> {
            StoreReply.Download d = StoreReply.download(StoreJson.object(b, StoreReply.MAX_BYTES), PKG, 12);
            long sum = 0;
            for (StoreReply.File f : d.files) {
                sum += f.size;
                if (f.name != null && (f.name.contains("/") || !f.name.endsWith(".obb")) || f.sha256 == null && f.sha1 == null) throw new AssertionError("file " + f.name);
            }
            if (sum > StoreReply.MAX_TOTAL || d.id.length() != 32 || !d.files.isEmpty() && !d.files.get(0).kind.equals("base")) throw new AssertionError("download");
        }, StoreReplyTest.download("ready", StoreReplyTest.file(0, "base", "base.apk", "10") + "," + StoreReplyTest.file(1, "obb", "main.1." + PKG + ".obb", "20")), StoreReplyTest.download("failed", null));
    }

    private static void apps(Map<String, Object> m) {
        for (Object o : (List<?>) m.get("apps")) {
            Map<?, ?> a = (Map<?, ?>) o;
            if (!StoreReply.isPackage((String) a.get("package")) || ((String) a.get("name")).length() > 120 || (Long) a.get("versionCode") < 0) throw new AssertionError("app " + a);
        }
    }

    private static void page(Map<String, Object> m) {
        apps(m);
        for (Object o : (List<?>) m.get("apps")) {
            Map<?, ?> a = (Map<?, ?>) o;
            links(a);
            if (a.get("stars") != null && ((List<?>) a.get("stars")).size() != 5 || a.get("permissions") != null && ((List<?>) a.get("permissions")).size() > 200) throw new AssertionError("page " + a);
        }
    }

    private static void links(Map<?, ?> m) {
        for (Map.Entry<?, ?> e : m.entrySet()) {
            if (e.getValue() instanceof Map) links((Map<?, ?>) e.getValue());
            if (!List.of("website", "privacyPolicy", "accountDeletion", "dataDeletion").contains(e.getKey())) continue;
            String s = (String) e.getValue();
            if (!s.startsWith("http") || s.length() > StoreReply.MAX_LINK || s.chars().anyMatch(c -> c <= ' ' || c >= 127)) throw new AssertionError("link " + s);
        }
    }

    private static int depth(Object o) {
        int most = 0;
        if (o instanceof Map) for (Object v : ((Map<?, ?>) o).values()) most = Math.max(most, depth(v));
        else if (o instanceof List) for (Object v : (List<?>) o) most = Math.max(most, depth(v));
        else return 0;
        return most + 1;
    }

    private static final String[] WORDS = {"{", "}", "[", "]", ",", ":", "\"", "\\", "\\u", "null", "true", "-1", "0", "1e9", "9223372036854775807", "4294967297", "\"\"", "{}", "[]", "\u0000", "\"../\"", "\"obb\"", "\"split\""};

    private static void fuzz(String name, int runs, long seed, Target t, String... seeds) throws Exception {
        Random r = new Random(seed);
        List<byte[]> pool = new ArrayList<>();
        for (String s : seeds) {
            pool.add(s.getBytes(StandardCharsets.UTF_8));
            try {
                t.run(s.getBytes(StandardCharsets.UTF_8));
            } catch (StoreReply.Refused expected) {
                continue;
            }
        }
        int taken = 0;
        for (int i = 0; i < runs; i++) {
            byte[] b = mutate(r, pool);
            try {
                t.run(b);
                taken++;
                if (pool.size() < 500) pool.add(b);
            } catch (StoreJson.Bad | StoreReply.Refused expected) {
                continue;
            } catch (RuntimeException | Error e) {
                throw new AssertionError(name + " seed " + seed + " run " + i + ": " + new String(b, StandardCharsets.ISO_8859_1), e);
            }
        }
        System.out.println("fuzz " + name + ": " + runs + " runs, " + taken + " taken");
    }

    private static byte[] mutate(Random r, List<byte[]> pool) {
        byte[] b = pool.get(r.nextInt(pool.size())).clone();
        for (int n = 1 + r.nextInt(3); n > 0; n--) {
            int at = r.nextInt(b.length + 1), end = Math.min(b.length, at + r.nextInt(12));
            byte[] put = new byte[0];
            switch (r.nextInt(4)) {
                case 0:
                    put = WORDS[r.nextInt(WORDS.length)].getBytes(StandardCharsets.UTF_8);
                    break;
                case 1:
                    put = new byte[] {(byte) r.nextInt(256)};
                    end = Math.min(b.length, at + 1);
                    break;
                case 2:
                    byte[] other = pool.get(r.nextInt(pool.size()));
                    int from = r.nextInt(other.length + 1);
                    put = java.util.Arrays.copyOfRange(other, from, Math.min(other.length, from + r.nextInt(40)));
                    end = at;
                    break;
                default:
                    break;
            }
            byte[] out = new byte[at + put.length + b.length - end];
            System.arraycopy(b, 0, out, 0, at);
            System.arraycopy(put, 0, out, at, put.length);
            System.arraycopy(b, end, out, at + put.length, b.length - end);
            b = out.length > 4096 ? java.util.Arrays.copyOf(out, 4096) : out;
        }
        return b;
    }
}
