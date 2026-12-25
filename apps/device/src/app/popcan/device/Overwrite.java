package app.popcan.device;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.channels.FileChannel;
import java.nio.file.Files;
import java.nio.file.LinkOption;
import java.nio.file.NoSuchFileException;
import java.nio.file.Path;
import java.nio.file.StandardOpenOption;
import java.nio.file.attribute.BasicFileAttributes;

/** Replaces the content of a file only while the file is the one the caller has read. */
final class Overwrite {
    static final int MAX_BYTES = 16 << 20;

    private Overwrite() {}

    static boolean same(Path file, long size, long mtime) throws IOException {
        try {
            BasicFileAttributes a = Files.readAttributes(file, BasicFileAttributes.class, LinkOption.NOFOLLOW_LINKS);
            return a.isRegularFile() && a.size() == size && a.lastModifiedTime().toMillis() == mtime;
        } catch (NoSuchFileException e) {
            return false;
        }
    }

    static boolean replace(Path file, byte[] content, long size, long mtime) throws IOException {
        try (FileChannel c = FileChannel.open(file, StandardOpenOption.WRITE, LinkOption.NOFOLLOW_LINKS)) {
            if (!same(file, size, mtime)) return false;
            c.truncate(0);
            for (ByteBuffer b = ByteBuffer.wrap(content); b.hasRemaining(); ) c.write(b);
            c.force(true);
            return true;
        } catch (NoSuchFileException e) {
            return false;
        }
    }
}
