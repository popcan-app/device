package app.popcan.device;

import app.popcan.device.AutofillEntries.Entry;
import java.util.ArrayList;
import java.util.List;
import java.util.Random;

public final class AutofillEntriesFuzz {
    private static final int COUNT = 50;
    private static final int ID = 256;
    private static final int TEXT = 16 * 1024;
    private static final char[] NASTY = {'\0', '\u0007', '‮', '⁦', '⁩', '\ud83d', '\ude00', 'a', ' ', '/'};

    public static void main(String[] args) {
        int runs = args.length > 0 ? Integer.parseInt(args[0]) : 100000;
        long seed = args.length > 1 ? Long.parseLong(args[1]) : 1;
        Random r = new Random(seed);
        for (int i = 0; i < runs; i++) {
            List<Entry> in = new ArrayList<>();
            int n = r.nextInt(80);
            for (int j = 0; j < n; j++) {
                in.add(r.nextInt(10) == 0 ? null : new Entry(maybe(r), str(r), str(r)));
            }
            List<Entry> out;
            try {
                out = AutofillEntries.normalize(in, COUNT, ID, TEXT, TEXT);
            } catch (RuntimeException | Error e) {
                throw new AssertionError("run " + i + " crashed", e);
            }
            if (out.size() > COUNT) throw new AssertionError("count over cap");
            for (Entry e : out) {
                if (e.id == null || e.id.isEmpty() || e.id.length() > ID || e.id.indexOf('\0') >= 0) throw new AssertionError("bad id");
                if (e.label.length() > TEXT || e.label.indexOf('\0') >= 0) throw new AssertionError("bad label");
                if (e.username.length() > TEXT || e.username.indexOf('\0') >= 0) throw new AssertionError("bad username");
            }
        }
        System.out.println("fuzz entries: " + runs + " runs");
    }

    private static String maybe(Random r) {
        return r.nextInt(8) == 0 ? null : str(r);
    }

    private static String str(Random r) {
        int len = r.nextInt(20) == 0 ? 16000 + r.nextInt(2000) : r.nextInt(16);
        StringBuilder b = new StringBuilder(len);
        for (int i = 0; i < len; i++) b.append(NASTY[r.nextInt(NASTY.length)]);
        return b.toString();
    }
}
