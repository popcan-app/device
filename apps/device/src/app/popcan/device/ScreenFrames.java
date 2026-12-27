package app.popcan.device;

import java.io.IOException;
import java.io.OutputStream;
import java.nio.ByteBuffer;

final class ScreenFrames {
    static final int MIN_BIT_RATE = 100_000;
    static final int MAX_BIT_RATE = 100_000_000;
    static final int BASE_BUF_BYTES = 16_384;
    static final int MAX_RETAINED_BUF_BYTES = 131_072;
    private static final int HEAD = 4;

    private final boolean lengths;
    private byte[] buf = new byte[BASE_BUF_BYTES];

    ScreenFrames(boolean lengths) {
        this.lengths = lengths;
    }

    int bufferCapacity() {
        return buf.length;
    }

    void write(OutputStream out, ByteBuffer frame) throws IOException {
        int size = frame.remaining();
        int head = lengths ? HEAD : 0;
        int total = head + size;
        if (buf.length < total) buf = new byte[total];
        if (lengths) {
            buf[0] = (byte) (size >>> 24);
            buf[1] = (byte) (size >>> 16);
            buf[2] = (byte) (size >>> 8);
            buf[3] = (byte) size;
        }
        try {
            frame.get(buf, head, size);
            out.write(buf, 0, total);
        } finally {
            if (buf.length > MAX_RETAINED_BUF_BYTES) buf = new byte[BASE_BUF_BYTES];
        }
    }

    static int bitRate(Object asked, int now) {
        if (!(asked instanceof Number)) return now;
        long v = ((Number) asked).longValue();
        return v < MIN_BIT_RATE || v > MAX_BIT_RATE ? now : (int) v;
    }
}
