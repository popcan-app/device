package app.popcan.device;

import java.io.IOException;
import java.io.OutputStream;
import java.nio.ByteBuffer;

final class ScreenFrames {
    static final int MIN_BIT_RATE = 100_000;
    static final int MAX_BIT_RATE = 100_000_000;
    private static final int HEAD = 4;

    private final boolean lengths;
    private byte[] buf = new byte[1 << 16];

    ScreenFrames(boolean lengths) {
        this.lengths = lengths;
    }

    void write(OutputStream out, ByteBuffer frame) throws IOException {
        int size = frame.remaining();
        int head = lengths ? HEAD : 0;
        if (buf.length < head + size) buf = new byte[head + size];
        if (lengths) ByteBuffer.wrap(buf).putInt(size);
        frame.get(buf, head, size);
        out.write(buf, 0, head + size);
    }

    static int bitRate(Object asked, int now) {
        if (!(asked instanceof Number)) return now;
        long v = ((Number) asked).longValue();
        return v < MIN_BIT_RATE || v > MAX_BIT_RATE ? now : (int) v;
    }
}
