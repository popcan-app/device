package app.popcan.device;

import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.Map;

public final class StoreReplyTest {
    static final String SHA256 = "0123456789abcdef".repeat(4);
    static final String PKG = "com.example.notes";

    private interface Step {
        Object run() throws Exception;
    }

    public static void main(String[] args) throws Exception {
        json();
        envelope();
        status();
        apps();
        downloads();
        names();
    }

    private static void json() throws Exception {
        Map<String, Object> m = object("{\"a\":[1,-2.5,1e2,true,false,null],\"b\":{\"c\":\"\\u0041\\n\\\"\"}, \"d\":9223372036854775807}");
        check(((List<?>) m.get("a")).get(0).equals(1L) && ((List<?>) m.get("a")).get(1).equals(-2.5) && ((List<?>) m.get("a")).get(2).equals(100.0), "numbers");
        check(((List<?>) m.get("a")).get(5) == null && m.get("d").equals(Long.MAX_VALUE), "null and a long");
        check(((Map<?, ?>) m.get("b")).get("c").equals("A\n\""), "escapes");
        String deep = "{\"a\":" + "[".repeat(100000) + "]".repeat(100000) + "}";
        for (String bad : new String[] {"", "[]", "null", "{", "{}x", "{\"a\"}", "{\"a\":1,}", "{\"a\":1 \"b\":2}", "{a:1}", "{\"a\":01}", "{\"a\":+1}", "{\"a\":1.}", "{\"a\":.5}",
                "{\"a\":NaN}", "{\"a\":1e999}", "{\"a\":9223372036854775808}", "{\"a\":tru}", "{\"a\":\"\\x\"}", "{\"a\":\"\\u00g0\"}", "{\"a\":\"\n\"}", "{\"a\":\"", "{\"a\":1,\"a\":2}", deep,
                "{\"a\":" + "1".repeat(70) + ".5}"}) {
            refused(() -> object(bad), bad.length() > 40 ? "long" : bad);
        }
        refused(() -> StoreJson.object(new byte[] {'{', '"', (byte) 0xc3, '"', ':', '1', '}'}, 100), "broken UTF-8");
        refused(() -> StoreJson.object("{\"a\":\"longer than the cap\"}".getBytes(StandardCharsets.UTF_8), 10), "over the cap");
        refused(() -> StoreJson.object(null, 10), "nothing");
    }

    private static void envelope() throws Exception {
        check(result("{\"v\":1,\"id\":\"r\",\"result\":{\"x\":1}}").get("x").equals(1L), "a result");
        for (String bad : new String[] {"{\"id\":\"r\",\"result\":{}}", "{\"v\":2,\"id\":\"r\",\"result\":{}}", "{\"v\":1,\"id\":\"q\",\"result\":{}}", "{\"v\":1,\"id\":\"r\"}", "{\"v\":1,\"id\":\"r\",\"result\":[]}", "{\"v\":1,\"error\":\"x\"}"}) {
            refused(() -> result(bad), bad);
        }
        String[][] codes = {{"\"rate_limited\"", "rate_limited"}, {"\"unknown_download\"", "aborted"}, {"\"something new\"", "internal"}, {"7", "internal"}, {"null", "internal"}};
        for (String[] c : codes) {
            try {
                result("{\"v\":1,\"id\":null,\"error\":{\"code\":" + c[0] + "}}");
                check(false, "an error passed as a result");
            } catch (StoreReply.Refused e) {
                check(e.code.equals(c[1]), c[0] + " became " + e.code);
            }
        }
    }

    private static void status() throws Exception {
        Map<String, Object> s = StoreReply.status(object("{\"mode\":\"microg\",\"account\":\"owner@example.com\",\"accounts\":[\"owner@example.com\"],\"signIn\":{\"state\":\"failed\",\"error\":\"odd\"},\"extra\":1}"));
        check(s.toString().equals("{mode=microg, account=owner@example.com, accounts=[owner@example.com], signIn={state=failed, error=internal}}"), s.toString());
        check(!StoreReply.status(object("{\"mode\":\"none\",\"account\":null,\"accounts\":[],\"signIn\":{\"state\":\"idle\"}}")).containsKey("account"), "no account");
        for (String bad : new String[] {"{}", "{\"mode\":\"root\",\"accounts\":[],\"signIn\":{\"state\":\"idle\"}}", "{\"mode\":\"none\",\"accounts\":[],\"signIn\":{\"state\":\"x\"}}",
                "{\"mode\":\"none\",\"accounts\":[\"\"],\"signIn\":{\"state\":\"idle\"}}", "{\"mode\":\"none\",\"accounts\":[\"a\\u0000b\"],\"signIn\":{\"state\":\"idle\"}}",
                "{\"mode\":\"none\",\"accounts\":[" + "\"a\",".repeat(16) + "\"a\"],\"signIn\":{\"state\":\"idle\"}}"}) {
            refused(() -> StoreReply.status(object(bad)), bad);
        }
        check(StoreReply.action(object("{\"action\":null}")) == null && StoreReply.action(object("{\"action\":\"consent\"}")).equals("consent"), "actions");
        refused(() -> StoreReply.action(object("{\"action\":\"run\"}")), "an unknown action");
    }

    private static void apps() throws Exception {
        String app = "{\"package\":\"" + PKG + "\",\"name\":\"No\\u0000tes\\ud800\",\"icon\":\"https://play-lh.googleusercontent.com/x\",\"rating\":99,\"free\":true,\"available\":true,\"versionCode\":12,"
                + "\"versionName\":\"1.2\",\"size\":5,\"certSha256\":[\"" + SHA256 + "\"],\"libraries\":[{\"package\":\"com.example.lib\",\"versionCode\":3}],\"description\":\"a\\nb\\u202e\","
                + "\"screenshots\":[\"https://example.com/a\",\"javascript:alert(1)\",\"http://example.com/b\",\"https://example.com/\\\"x\"],\"surprise\":{}}";
        Map<String, Object> d = StoreReply.details(object("{\"apps\":[" + app + "],\"missing\":[\"com.example.other\"]}"), List.of("com.example.gone", PKG));
        Map<String, Object> a = StoreReply.map(((List<?>) d.get("apps")).get(0));
        check(a.get("name").equals("Notes\ufffd") && a.get("rating").equals(5.0) && a.get("versionCode").equals(12L) && a.get("developer").equals(""), "cleaned " + a);
        check(a.get("screenshots").equals(List.of("https://example.com/a")) && a.get("certSha256").equals(List.of(SHA256)) && !a.containsKey("surprise") && a.get("description").equals("a\nb\u202e"), "kept " + a);
        check(d.get("missing").equals(List.of("com.example.gone")), "missing is what was asked and not answered");
        Map<String, Object> s = StoreReply.search(object("{\"apps\":[" + app + "," + app + "],\"next\":\"n\"}"));
        check(((List<?>) s.get("apps")).size() == 1 && s.get("next").equals("n") && !StoreReply.map(((List<?>) s.get("apps")).get(0)).containsKey("certSha256"), "search " + s);
        check(!StoreReply.search(object("{\"apps\":[],\"next\":null}")).containsKey("next"), "the last page");
        refused(() -> StoreReply.details(object("{\"apps\":[" + app + "]}"), List.of("com.example.gone")), "an app nobody asked for");
        refused(() -> StoreReply.search(object("{\"apps\":[" + "{},".repeat(50) + "{}]}")), "51 apps");
        refused(() -> StoreReply.search(object("{\"apps\":[],\"next\":\"" + "x".repeat(4097) + "\"}")), "a long page token");
        for (String[] swap : new String[][] {{PKG, "../../etc"}, {SHA256, SHA256.toUpperCase()}, {"\"versionCode\":12", "\"versionCode\":-1"}, {"\"size\":5", "\"size\":1.5"}, {"\"versionCode\":12", "\"versionCode\":\"12\""}}) {
            refused(() -> StoreReply.details(object("{\"apps\":[" + app.replace(swap[0], swap[1]) + "]}"), List.of(PKG, "../../etc")), swap[1]);
        }
        String big = StoreReply.map(((List<?>) StoreReply.search(object("{\"apps\":[{\"package\":\"" + PKG + "\",\"name\":\"" + "\ud83d\ude00".repeat(100) + "\"}]}")).get("apps")).get(0)).get("name").toString();
        check(big.length() == 120 && Character.isLowSurrogate(big.charAt(119)), "a name is cut between characters");
    }

    static String download(String state, String files) {
        return "{\"download\":\"0123456789abcdef0123456789abcdef\",\"package\":\"" + PKG + "\",\"versionCode\":12,\"state\":\"" + state + "\",\"received\":1,\"total\":2" + (files == null ? "" : ",\"files\":[" + files + "]") + "}";
    }

    static String file(int n, String kind, String name, String size) {
        return "{\"file\":" + n + ",\"name\":\"" + name + "\",\"kind\":\"" + kind + "\",\"size\":" + size + ",\"sha256\":\"" + SHA256 + "\"}";
    }

    private static StoreReply.Download read(String text) throws Exception {
        return StoreReply.download(object(text), PKG, 12);
    }

    private static void downloads() throws Exception {
        String base = file(0, "base", "base.apk", "10"), split = file(1, "split", "../../x", "20"), obb = file(2, "obb", "main.12." + PKG + ".obb", "30");
        StoreReply.Download d = read(download("ready", base + "," + split + "," + obb));
        check(d.files.size() == 3 && d.files.get(1).name == null && d.files.get(2).name.startsWith("main.") && !d.running() && read(download("queued", null)).running(), "files");
        check(read(download("failed", null)).error.equals("internal"), "a failure without a code");
        for (String bad : new String[] {split, base + "," + base, base + "," + file(0, "split", "a", "1"), split + "," + base, base + "," + file(1, "split", "a", "0"), base + "," + file(1, "split", "a", "4294967297"),
                file(0, "base", "a", "4294967296") + "," + file(1, "split", "a", "4294967296") + "," + file(2, "split", "a", "1"), base + "," + file(1, "obb", "main.1.com.example.other.obb", "1"),
                base + "," + file(1, "obb", "../main.1." + PKG + ".obb", "1"), base + "," + obb + "," + file(3, "obb", "main.12." + PKG + ".obb", "1"), base + "," + file(1, "script", "a", "1"),
                base.replace("sha256", "sha1"), base + (",{}").repeat(128)}) {
            refused(() -> read(download("ready", bad)), bad.length() > 300 ? "long" : bad);
        }
        refused(() -> read(download("done", null)), "an unknown state");
        refused(() -> StoreReply.download(object(download("ready", base)), PKG, 13), "another version");
        refused(() -> StoreReply.download(object(download("ready", base)), "com.example.other", 12), "another app");
        refused(() -> read(download("ready", base).replace("0123456789abcdef0123456789abcdef", "../up")), "an odd id");
    }

    private static void names() {
        for (String good : new String[] {"a.b", "com.example.notes", "com.Example_1.x2"}) check(StoreReply.isPackage(good), good);
        for (String bad : new String[] {"", "a", "ab", "com", "com.", ".com", "com..x", "com.1x", "com.x/y", "com.x y", "com.ex\u00e4mple", "a." + "b".repeat(222)}) check(!StoreReply.isPackage(bad), bad);
        for (String bad : new String[] {"main." + PKG + ".obb", "main.." + PKG + ".obb", "main.-1." + PKG + ".obb", "main.12345678901." + PKG + ".obb", "main.1.com.example.obb", "x.1." + PKG + ".obb"}) check(!StoreReply.obb(bad, PKG), bad);
        check(StoreReply.obb("patch.7." + PKG + ".obb", PKG), "a patch file");
    }

    static Map<String, Object> object(String s) throws StoreJson.Bad {
        return StoreJson.object(s.getBytes(StandardCharsets.UTF_8), StoreReply.MAX_BYTES);
    }

    private static Map<String, Object> result(String s) throws Exception {
        return StoreReply.result(s.getBytes(StandardCharsets.UTF_8), "r");
    }

    private static void refused(Step s, String what) throws Exception {
        try {
            s.run();
        } catch (StoreJson.Bad e) {
            return;
        }
        throw new AssertionError("taken: " + what);
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
