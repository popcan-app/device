package app.popcan.device;

import java.util.Arrays;
import java.util.List;

public final class SavedFilesTest {
    private static void same(String what, Object got, Object want) {
        if (got == null ? want != null : !got.equals(want)) throw new AssertionError(what + ": " + got + ", want " + want);
    }

    private static SavedFiles.Row row(int user, String path, long size, long time) {
        return new SavedFiles.Row(user, "com.example.a", "saved", path, "text/plain", size, time, time, false);
    }

    private static String paths(List<SavedFiles.Row> rows) {
        StringBuilder b = new StringBuilder();
        for (SavedFiles.Row r : rows) b.append(r.id).append(r.path).append(' ');
        return b.toString().trim();
    }

    public static void main(String[] args) {
        SavedFiles s = new SavedFiles();
        String log = s.add(row(0, "/Download/a\tb\n.txt", 5, 1000)) + s.add(row(10, "/x", 6, 2000)) + s.add(row(0, "/y", 7, 3000));
        same("told once", s.add(row(10, "/x", 6, 2000)), null);
        same("after", paths(s.after(1, 0, 10)), "2/x 3/y");
        same("since", paths(s.after(0, 2500, 10)), "3/y");
        same("limit", paths(s.after(0, 0, 2)), "1/Download/a\tb\n.txt 2/x");
        log += s.moved(10, "/x", "/z");
        same("another user's", s.moved(0, "/z", "/q"), null);
        SavedFiles again = SavedFiles.read(log + "f\tbroken\nf\t9\n\nm\t0\t%\t%\nf\t99");
        same("read back", paths(again.after(0, 0, 10)), paths(s.after(0, 0, 10)));
        same("the last id", again.last(), 3L);
        same("the app", again.after(0, 0, 1).get(0).pkg, "com.example.a");
        same("compact", SavedFiles.read(s.text(4000)).text(4000), s.text(4000));

        same("a month later", s.text(4000 + SavedFiles.KEEP_MS), "l\t3\n");
        SavedFiles old = SavedFiles.read(s.text(4000));
        old.add(row(0, "/new", 1, 5000));
        same("ids go on", old.last(), 4L);
        for (int i = 0; i < SavedFiles.MAX + 5; i++) old.add(row(0, "/many" + i, 1, 6000));
        same("bounded", old.size(), SavedFiles.MAX);
        String deep = "/" + "x".repeat(4000);
        for (int i = 0; i < SavedFiles.MAX; i++) old.add(row(0, deep + i, 1, 7000));
        old.moved(0, deep + (SavedFiles.MAX - 1), deep + "moved");
        String text = old.text(7000);
        same("bounded with long names", text.length() <= SavedFiles.MAX_TEXT + 64 && old.size() > 100, true);
        same("the newest stay", SavedFiles.read(text).last(), old.last());
        same("read back with long names", SavedFiles.read(text).text(7000), text);

        same("a print", Arrays.toString(SavedFiles.whose("com.android.printspooler", null, "android-app://com.example.a", "/Download/a.pdf")), "[print, com.example.a]");
        same("an app that says so", Arrays.toString(SavedFiles.whose("com.example.b", null, "android-app://com.example.a", "/Download/a.pdf")), "[saved, com.example.b]");
        same("a download", Arrays.toString(SavedFiles.whose("com.example.b", "https://x/", null, "/Download/a.pdf")), "[download, com.example.b]");
        same("the browser", Arrays.toString(SavedFiles.whose("org.chromium.chrome", null, null, "/Download/a.pdf")), "[download, org.chromium.chrome]");
        same("the browser elsewhere", Arrays.toString(SavedFiles.whose("org.chromium.chrome", null, null, "/Pictures/a.png")), "[saved, org.chromium.chrome]");
        same("nobody", Arrays.toString(SavedFiles.whose("com.android.providers.media", null, null, "/a")), "[saved, null]");
        same("a service of the media store", Arrays.toString(SavedFiles.whose("com.android.soundpicker", null, null, "/a")), "[saved, null]");
        System.out.println("SavedFilesTest ok");
    }
}
