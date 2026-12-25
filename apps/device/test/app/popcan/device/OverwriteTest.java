package app.popcan.device;

import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.FileTime;

public final class OverwriteTest {
    public static void main(String[] args) throws Exception {
        Path dir = Files.createTempDirectory("overwrite");
        Path f = dir.resolve("notes.txt");
        write(f, "first version", 1000);
        check("a file that was not touched is replaced", Overwrite.replace(f, bytes("mine"), 13, 1000));
        check("the whole content is the new one", read(f).equals("mine"));

        write(f, "first version", 1000);
        write(f, "other version", 2000);
        check("a file changed since it was read is kept", !Overwrite.replace(f, bytes("mine"), 13, 1000));
        write(f, "longer than the first version", 1000);
        check("another size is another file", !Overwrite.replace(f, bytes("mine"), 13, 1000));
        check("what is there stays", read(f).equals("longer than the first version"));

        Files.delete(f);
        check("a deleted file does not come back", !Overwrite.replace(f, bytes("mine"), 13, 1000) && !Files.exists(f));

        Path other = dir.resolve("other.txt");
        write(other, "first version", 1000);
        Files.createSymbolicLink(f, other);
        boolean kept;
        try {
            kept = !Overwrite.replace(f, bytes("mine"), 13, 1000);
        } catch (java.io.IOException e) {
            kept = true;
        }
        check("a link is not followed", kept && read(other).equals("first version"));

        Files.delete(f);
        Files.delete(other);
        Files.delete(dir);
        System.out.println("OverwriteTest ok");
    }

    private static void write(Path f, String text, long mtime) throws Exception {
        Files.write(f, bytes(text));
        Files.setLastModifiedTime(f, FileTime.fromMillis(mtime));
    }

    private static byte[] bytes(String s) {
        return s.getBytes(StandardCharsets.UTF_8);
    }

    private static String read(Path f) throws Exception {
        return new String(Files.readAllBytes(f), StandardCharsets.UTF_8);
    }

    private static void check(String what, boolean ok) {
        if (!ok) throw new AssertionError(what);
    }
}
