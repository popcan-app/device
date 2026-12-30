package app.popcan.device;

import java.nio.charset.StandardCharsets;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Base64;
import java.util.List;
import java.util.Locale;

/** The files apps left on the shared storage, oldest first; the text form is one line for each change. */
final class SavedFiles {
    static final int MAX = 2000, MAX_TEXT = 1 << 20;
    static final long KEEP_MS = 30L * 24 * 3600 * 1000;
    static final String SPOOLER = "com.android.printspooler", CHROMIUM = "org.chromium.chrome";
    private static final String ASKER = "android-app://";

    static final class Row {
        long id;
        final int user;
        final String pkg, kind;
        String path;
        final String type;
        final long size, mtime, time;
        final boolean own;

        Row(int user, String pkg, String kind, String path, String type, long size, long mtime, long time, boolean own) {
            this.user = user;
            this.pkg = pkg;
            this.kind = kind;
            this.path = path;
            this.type = type;
            this.size = size;
            this.mtime = mtime;
            this.time = time;
            this.own = own;
        }
    }

    private final ArrayDeque<Row> rows = new ArrayDeque<>();
    private long last, text;

    long last() {
        return last;
    }

    int size() {
        return rows.size();
    }

    /** Gives the row its id and returns the lines to keep, or null when the same file was told already. */
    String add(Row r) {
        for (Row o : rows) {
            if (o.user == r.user && o.path.equals(r.path) && o.size == r.size && o.mtime == r.mtime) return null;
        }
        r.id = ++last;
        String line = line(r);
        keep(r, line);
        return line;
    }

    String moved(int user, String from, String to) {
        boolean any = false;
        for (Row r : rows) {
            if (r.user == user && r.path.equals(from)) {
                text -= line(r).length();
                r.path = to;
                text += line(r).length();
                any = true;
            }
        }
        cut();
        return any ? "m\t" + user + "\t" + pack(from) + "\t" + pack(to) + "\n" : null;
    }

    private void trim(long now) {
        cut();
        while (!rows.isEmpty() && rows.peek().time < now - KEEP_MS) drop();
    }

    private void cut() {
        while (rows.size() > MAX || text > MAX_TEXT) drop();
    }

    private void drop() {
        text -= line(rows.poll()).length();
    }

    private void keep(Row r, String line) {
        rows.add(r);
        text += line.length();
        trim(r.time);
    }

    List<Row> after(long after, long since, int limit) {
        List<Row> out = new ArrayList<>();
        for (Row r : rows) {
            if (r.id <= after || r.time < since) continue;
            if (out.size() == limit) break;
            out.add(r);
        }
        return out;
    }

    String text(long now) {
        trim(now);
        StringBuilder b = new StringBuilder("l\t" + last + "\n");
        for (Row r : rows) b.append(line(r));
        return b.toString();
    }

    static SavedFiles read(String text) {
        SavedFiles s = new SavedFiles();
        for (String line : text.split("\n")) {
            String[] f = line.split("\t", -1);
            try {
                if (f[0].equals("l") && f.length == 2) {
                    s.last = Math.max(s.last, Long.parseLong(f[1]));
                } else if (f[0].equals("m") && f.length == 4) {
                    s.moved(Integer.parseInt(f[1]), unpack(f[2]), unpack(f[3]));
                } else if (f[0].equals("f") && f.length == 11) {
                    Row r = new Row(Integer.parseInt(f[2]), f[3].isEmpty() ? null : unpack(f[3]), f[4], unpack(f[5]), unpack(f[6]),
                            Long.parseLong(f[7]), Long.parseLong(f[8]), Long.parseLong(f[9]), f[10].equals("1"));
                    r.id = Long.parseLong(f[1]);
                    s.last = Math.max(s.last, r.id);
                    s.keep(r, line(r));
                }
            } catch (IllegalArgumentException ignored) {
            }
        }
        return s;
    }

    private static String line(Row r) {
        return "f\t" + r.id + "\t" + r.user + "\t" + (r.pkg == null ? "" : pack(r.pkg)) + "\t" + r.kind + "\t" + pack(r.path) + "\t" + pack(r.type)
                + "\t" + r.size + "\t" + r.mtime + "\t" + r.time + "\t" + (r.own ? 1 : 0) + "\n";
    }

    private static String pack(String s) {
        return Base64.getEncoder().encodeToString(s.getBytes(StandardCharsets.UTF_8));
    }

    private static String unpack(String s) {
        return new String(Base64.getDecoder().decode(s), StandardCharsets.UTF_8);
    }

    /** Whether the media store names no app, or one of those that share a uid with it and with Android's downloads. */
    static boolean nobody(String owner) {
        return owner == null || owner.isEmpty() || owner.startsWith("com.android.providers.") || owner.equals("com.android.soundpicker") || owner.equals("com.android.mtp");
    }

    /** The kind and the app of a file by its row in the media store. */
    static String[] whose(String owner, String downloadUri, String referer, String path) {
        if (SPOOLER.equals(owner)) {
            return new String[] {"print", referer != null && referer.startsWith(ASKER) ? referer.substring(ASKER.length()) : null};
        }
        boolean download = downloadUri != null && !downloadUri.isEmpty()
                || CHROMIUM.equals(owner) && path.toLowerCase(Locale.ROOT).startsWith("/download/");
        return new String[] {download ? "download" : "saved", nobody(owner) ? null : owner};
    }
}
