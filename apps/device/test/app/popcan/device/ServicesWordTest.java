package app.popcan.device;

public final class ServicesWordTest {
    public static void main(String[] args) {
        for (String text : new String[] {"", "\n", "microg", "microg=", "microg=true", " microg=1", "microg=1 ", "microg=10", "store=0\nmicrog=0\n", "{\"microg\":1}"}) {
            check(ServicesWord.parse(text).equals(ServicesWord.OFF), "off from " + text);
        }
        for (boolean microg : new boolean[] {false, true}) {
            for (boolean store : new boolean[] {false, true}) {
                ServicesWord w = new ServicesWord(microg, store);
                check(ServicesWord.parse(w.text()).equals(w), "round trip " + w.text());
                check(w.with(null, null).equals(w), "nothing asked changes nothing");
                check(w.with(true, null).microg && w.with(true, null).store == store, "only microg");
                check(!w.with(null, false).store && w.with(null, false).microg == microg, "only the store");
            }
        }
        ServicesWord before = new ServicesWord(true, false), asked = new ServicesWord(false, true);
        check(before.and(asked).equals(ServicesWord.OFF), "a failed change leaves what was on before and is still asked for");
        check(new ServicesWord(true, false).and(new ServicesWord(true, true)).equals(new ServicesWord(true, false)), "the part that worked before stays");
    }

    private static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
}
