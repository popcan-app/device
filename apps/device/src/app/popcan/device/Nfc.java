package app.popcan.device;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.PackageManager;
import android.content.pm.ResolveInfo;
import android.content.pm.ServiceInfo;
import android.content.res.XmlResourceParser;
import android.net.LocalSocket;
import android.net.Uri;
import android.nfc.NdefMessage;
import android.nfc.NdefRecord;
import android.nfc.NfcAdapter;
import android.nfc.cardemulation.HostApduService;
import android.os.Process;
import android.os.SystemClock;
import android.util.Base64;
import android.util.Log;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;
import java.util.Arrays;
import java.util.List;
import java.util.concurrent.Executors;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicLong;
import org.json.JSONArray;
import org.json.JSONObject;
import org.xmlpull.v1.XmlPullParser;

final class Nfc {
    private static final String SOCKET = "popcan.nfc";
    static final String FEATURE = "android.hardware.nfc.any";
    static final int MAX_APDU = 0xFEFF;
    static final int MAX_NDEF = 0xFFFC;
    private static final int MAX_HCE_SERVICES = 50;
    private static final int MAX_AIDS = 100;
    private static final String ANDROID_NS = "http://schemas.android.com/apk/res/android";
    private static final long WRITE_MS = 5;
    private static final byte[] NAK = {0x00};
    private static final byte[] ACK = {0x0A};

    private static final Object lock = new Object();
    private static final SecureRandom random = new SecureRandom();
    private static final ScheduledExecutorService timer = Executors.newSingleThreadScheduledExecutor(r -> {
        Thread t = new Thread(r, "popcan-nfc-timer");
        t.setDaemon(true);
        return t;
    });
    private static Context ctx;
    private static OutputStream out;
    private static String rf = "off";
    private static String polling = "-";
    private static String listening = "-";
    private static String lastState = "";
    private static final AtomicLong nextGen = new AtomicLong(System.currentTimeMillis());
    private static Remote current;

    private Nfc() {}

    private abstract static class Remote {
        final long gen = nextGen.incrementAndGet();
        final String id = Long.toString(gen);
        boolean active;

        abstract String kind();

        JSONObject describe() throws Exception {
            return new JSONObject().put("id", id).put("kind", kind()).put("active", active);
        }
    }

    private abstract static class Tag extends Remote {
        byte[] lastNdef;
        boolean dirty;

        String kind() {
            return "tag";
        }

        abstract byte[] handle(byte[] cmd);

        abstract boolean writes(byte[] cmd);

        abstract byte[] ndef();

        abstract String line();

        void changed() {
            if (dirty) return;
            dirty = true;
            timer.schedule(() -> written(this), 300, TimeUnit.MILLISECONDS);
        }
    }

    static final class Tag2 extends Tag {
        final byte[] mem;
        final int pages;
        final int userEnd;
        final byte[] version;

        Tag2(String chip, byte[] uid, byte[] ndef, byte[] memory, boolean readOnly) throws Server.Failure {
            int ccSize;
            switch (chip) {
                case "ntag213":
                    pages = 45;
                    ccSize = 0x12;
                    version = new byte[] {0x00, 0x04, 0x04, 0x02, 0x01, 0x00, 0x0F, 0x03};
                    break;
                case "ntag215":
                    pages = 135;
                    ccSize = 0x3E;
                    version = new byte[] {0x00, 0x04, 0x04, 0x02, 0x01, 0x00, 0x11, 0x03};
                    break;
                case "ntag216":
                    pages = 231;
                    ccSize = 0x6D;
                    version = new byte[] {0x00, 0x04, 0x04, 0x02, 0x01, 0x00, 0x13, 0x03};
                    break;
                default:
                    throw new Server.Failure("bad_params", "chip: ntag213, ntag215 or ntag216");
            }
            userEnd = pages - 6;
            mem = new byte[pages * 4];
            if (memory != null) {
                if (memory.length < 16 || memory.length > mem.length) throw new Server.Failure("bad_params", "memory: 16 to " + mem.length + " bytes");
                System.arraycopy(memory, 0, mem, 0, memory.length);
                lastNdef = ndef();
                return;
            }
            if (uid == null) {
                uid = new byte[7];
                random.nextBytes(uid);
                uid[0] = 0x04;
            }
            if (uid.length != 7) throw new Server.Failure("bad_params", "uid: 7 bytes for a type 2 tag");
            System.arraycopy(uid, 0, mem, 0, 3);
            mem[3] = (byte) (0x88 ^ uid[0] ^ uid[1] ^ uid[2]);
            System.arraycopy(uid, 3, mem, 4, 4);
            mem[8] = (byte) (uid[3] ^ uid[4] ^ uid[5] ^ uid[6]);
            mem[9] = 0x48;
            mem[12] = (byte) 0xE1;
            mem[13] = 0x10;
            mem[14] = (byte) ccSize;
            byte[] tlv = tlv(ndef == null ? new byte[0] : ndef);
            if (tlv.length > ccSize * 8) throw new Server.Failure("bad_params", "the NDEF message does not fit " + chip);
            System.arraycopy(tlv, 0, mem, 16, tlv.length);
            if (readOnly) {
                mem[10] = (byte) 0xFF;
                mem[11] = (byte) 0xFF;
                mem[15] = 0x0F;
            }
            lastNdef = ndef();
        }

        static byte[] tlv(byte[] ndef) {
            int head = ndef.length < 0xFF ? 2 : 4;
            byte[] t = new byte[head + ndef.length + 1];
            t[0] = 0x03;
            if (head == 2) {
                t[1] = (byte) ndef.length;
            } else {
                t[1] = (byte) 0xFF;
                t[2] = (byte) (ndef.length >> 8);
                t[3] = (byte) ndef.length;
            }
            System.arraycopy(ndef, 0, t, head, ndef.length);
            t[t.length - 1] = (byte) 0xFE;
            return t;
        }

        String line() {
            byte[] uid = new byte[7];
            System.arraycopy(mem, 0, uid, 0, 3);
            System.arraycopy(mem, 4, uid, 3, 4);
            return hex(uid) + " 4400 00 t2t";
        }

        byte[] handle(byte[] c) {
            if (c.length == 0) return NAK;
            int op = c[0] & 0xFF;
            if (op == 0x30 && c.length >= 2) {
                int a = c[1] & 0xFF;
                if (a >= pages) return NAK;
                byte[] r = new byte[16];
                for (int i = 0; i < 16; i++) r[i] = mem[(a * 4 + i) % mem.length];
                return r;
            }
            if (op == 0x3A && c.length >= 3) {
                int a = c[1] & 0xFF, b = c[2] & 0xFF;
                if (a > b || b >= pages) return NAK;
                return Arrays.copyOfRange(mem, a * 4, (b + 1) * 4);
            }
            if (op == 0xA2 && c.length >= 6) return write(c[1] & 0xFF, c);
            if (op == 0x60) return version.clone();
            if (op == 0x3C) return new byte[32];
            return NAK;
        }

        boolean writes(byte[] c) {
            return c.length > 0 && c[0] == (byte) 0xA2;
        }

        private byte[] write(int a, byte[] c) {
            if (a < 2 || a >= pages) return NAK;
            if (a == 2) {
                mem[10] |= c[4];
                mem[11] |= c[5];
                return ACK;
            }
            if (a == 3 || a == userEnd + 1) {
                for (int i = 0; i < 4; i++) mem[a * 4 + i] |= c[2 + i];
                return ACK;
            }
            if (a <= userEnd) {
                if (mem[15] != 0) return NAK;
                System.arraycopy(c, 2, mem, a * 4, 4);
                changed();
                return ACK;
            }
            System.arraycopy(c, 2, mem, a * 4, 4);
            return ACK;
        }

        byte[] ndef() {
            int end = (userEnd + 1) * 4;
            int i = 16;
            while (i < end) {
                int t = mem[i] & 0xFF;
                if (t == 0x00) {
                    i++;
                    continue;
                }
                if (t == 0xFE || i + 1 >= end) return null;
                int len = mem[i + 1] & 0xFF, head = 2;
                if (len == 0xFF) {
                    if (i + 3 >= end) return null;
                    len = (mem[i + 2] & 0xFF) << 8 | (mem[i + 3] & 0xFF);
                    head = 4;
                }
                if (i + head + len > end) return null;
                if (t == 0x03) return Arrays.copyOfRange(mem, i + head, i + head + len);
                i += head + len;
            }
            return null;
        }
    }

    static final class Tag4 extends Tag {
        static final byte[] AID = {(byte) 0xD2, 0x76, 0x00, 0x00, (byte) 0x85, 0x01, 0x01};
        final byte[] uid;
        final byte[] file;
        final byte[] cc;
        final boolean readOnly;
        boolean selectedApp;
        int selected;

        Tag4(byte[] uid, byte[] ndef, boolean readOnly) throws Server.Failure {
            if (uid == null) {
                uid = new byte[7];
                random.nextBytes(uid);
                uid[0] = 0x04;
            }
            if (uid.length != 4 && uid.length != 7 && uid.length != 10) throw new Server.Failure("bad_params", "uid: 4, 7 or 10 bytes");
            this.uid = uid;
            this.readOnly = readOnly;
            byte[] msg = ndef == null ? new byte[0] : ndef;
            file = new byte[Math.min(0xFFFE, Math.max(4096, msg.length + 2))];
            file[0] = (byte) (msg.length >> 8);
            file[1] = (byte) msg.length;
            System.arraycopy(msg, 0, file, 2, msg.length);
            cc = new byte[] {0x00, 0x0F, 0x20, 0x00, (byte) 0xFF, 0x00, (byte) 0xFF, 0x04, 0x06, (byte) 0xE1, 0x04,
                (byte) (file.length >> 8), (byte) file.length, 0x00, (byte) (readOnly ? 0xFF : 0x00)};
            lastNdef = ndef();
        }

        String line() {
            return hex(uid) + " " + atqa(uid) + " 20 isodep 78807002";
        }

        byte[] handle(byte[] c) {
            if (c.length < 4) return sw(0x6700);
            if (c[0] != 0x00) return sw(0x6E00);
            int ins = c[1] & 0xFF, p1 = c[2] & 0xFF, p2 = c[3] & 0xFF;
            int lc = c.length > 5 ? c[4] & 0xFF : 0;
            if (c.length > 5 && 5 + lc > c.length) return sw(0x6700);
            byte[] data = c.length > 5 ? Arrays.copyOfRange(c, 5, 5 + lc) : new byte[0];
            switch (ins) {
                case 0xA4:
                    if (p1 == 0x04) {
                        selectedApp = Arrays.equals(data, AID);
                        selected = 0;
                        return sw(selectedApp ? 0x9000 : 0x6A82);
                    }
                    if (p1 != 0x00) return sw(0x6A86);
                    if (!selectedApp || data.length != 2) return sw(0x6A82);
                    if (data[0] == (byte) 0xE1 && data[1] == 0x03) {
                        selected = 1;
                    } else if (data[0] == (byte) 0xE1 && data[1] == 0x04) {
                        selected = 2;
                    } else {
                        return sw(0x6A82);
                    }
                    return sw(0x9000);
                case 0xB0: {
                    if (selected == 0) return sw(0x6986);
                    byte[] f = selected == 1 ? cc : file;
                    int off = p1 << 8 | p2;
                    int le = c.length == 5 ? (c[4] & 0xFF) == 0 ? 256 : c[4] & 0xFF : 256;
                    if (off > f.length) return sw(0x6B00);
                    int n = Math.min(le, f.length - off);
                    byte[] r = new byte[n + 2];
                    System.arraycopy(f, off, r, 0, n);
                    r[n] = (byte) 0x90;
                    return r;
                }
                case 0xD6: {
                    if (selected != 2) return sw(0x6986);
                    if (readOnly) return sw(0x6982);
                    int off = p1 << 8 | p2;
                    if (off + data.length > file.length) return sw(0x6B00);
                    System.arraycopy(data, 0, file, off, data.length);
                    changed();
                    return sw(0x9000);
                }
                default:
                    return sw(0x6D00);
            }
        }

        boolean writes(byte[] c) {
            return c.length > 1 && c[1] == (byte) 0xD6;
        }

        byte[] ndef() {
            int n = (file[0] & 0xFF) << 8 | (file[1] & 0xFF);
            if (n + 2 > file.length) return null;
            return Arrays.copyOfRange(file, 2, 2 + n);
        }
    }

    static final class Card extends Remote {
        final String line;
        final long timeoutMs;
        long pending;

        Card(String line, long timeoutMs) {
            this.line = line;
            this.timeoutMs = timeoutMs;
        }

        String kind() {
            return "card";
        }
    }

    static final class Reader extends Remote {
        long seq;
        long waiting;
        byte[] response;

        String kind() {
            return "reader";
        }
    }

    static void start(Context c) {
        ctx = c.getApplicationContext();
        if (!available(ctx)) return;
        try {
            ctx.registerReceiver(new BroadcastReceiver() {
                @Override
                public void onReceive(Context c, Intent i) {
                    stateChanged();
                }
            }, new IntentFilter(NfcAdapter.ACTION_ADAPTER_STATE_CHANGED), Context.RECEIVER_EXPORTED);
        } catch (RuntimeException e) {
            Log.w(App.TAG, "nfc state receiver: " + e);
        }
        Thread t = new Thread(Nfc::loop, "popcan-nfc");
        t.setDaemon(true);
        t.start();
    }

    static void refreshCards(Context c) {
        if (!available(c)) return;
        c.sendBroadcast(new Intent(Intent.ACTION_MANAGED_PROFILE_REMOVED)
                .setPackage("com.android.nfc")
                .addFlags(Intent.FLAG_RECEIVER_REGISTERED_ONLY)
                .putExtra(Intent.EXTRA_USER, Process.myUserHandle()));
    }

    static boolean available(Context c) {
        return c.getPackageManager().hasSystemFeature(FEATURE);
    }

    private static NfcAdapter adapter() {
        try {
            return NfcAdapter.getDefaultAdapter(ctx);
        } catch (RuntimeException e) {
            return null;
        }
    }

    private static boolean enabled() {
        NfcAdapter a = adapter();
        try {
            return a != null && a.isEnabled();
        } catch (RuntimeException e) {
            return false;
        }
    }

    static JSONObject state(App app) throws Exception {
        JSONObject r = new JSONObject().put("available", available(app)).put("enabled", enabled());
        synchronized (lock) {
            r.put("rf", rf).put("polling", techs(polling)).put("listening", techs(listening));
            r.put("remote", current == null ? JSONObject.NULL : current.describe());
        }
        return r.put("hce", hceServices(app));
    }

    static JSONObject enable(App app, JSONObject p) throws Exception {
        if (!available(app)) throw new Server.Failure("hal_unavailable", "this image has no NFC");
        Object on = p.opt("on");
        if (!(on instanceof Boolean)) throw new Server.Failure("bad_params", "on must be a boolean");
        NfcAdapter a = adapter();
        if (a == null) throw new Server.Failure("hal_unavailable", "no NFC adapter");
        boolean ok = (boolean) NfcAdapter.class.getMethod((Boolean) on ? "enable" : "disable").invoke(a);
        if (!ok) throw new Server.Failure("rejected", "the NFC service refused");
        return new JSONObject().put("enabled", on);
    }

    static JSONObject tag(JSONObject p) throws Exception {
        Object type = p.opt("type");
        if (!(type instanceof Integer) || ((Integer) type != 2 && (Integer) type != 4)) throw new Server.Failure("bad_params", "type: 2 or 4");
        byte[] uid = p.has("uid") ? hexParam(p, "uid", 10) : null;
        byte[] ndef = ndefParam(p);
        boolean readOnly = p.optBoolean("readOnly", false);
        Tag t;
        if ((Integer) type == 2) {
            byte[] memory = p.has("memory") ? b64Param(p, "memory", 231 * 4) : null;
            if (memory != null && ndef != null) throw new Server.Failure("bad_params", "give memory or an NDEF message, not both");
            t = new Tag2(p.optString("chip", "ntag216"), uid, ndef, memory, readOnly);
        } else {
            if (p.has("memory")) throw new Server.Failure("bad_params", "memory is for type 2 tags");
            t = new Tag4(uid, ndef, readOnly);
        }
        present(t, "listen " + t.gen + " " + t.line());
        return new JSONObject().put("id", t.id);
    }

    static JSONObject card(JSONObject p) throws Exception {
        byte[] uid = p.has("uid") ? hexParam(p, "uid", 10) : null;
        if (uid == null) {
            uid = new byte[4];
            random.nextBytes(uid);
            uid[0] = 0x08;
        }
        if (uid.length != 4 && uid.length != 7 && uid.length != 10) throw new Server.Failure("bad_params", "uid: 4, 7 or 10 bytes");
        byte[] atqa = p.has("atqa") ? hexParam(p, "atqa", 2) : null;
        if (atqa != null && atqa.length != 2) throw new Server.Failure("bad_params", "atqa: 2 bytes");
        byte[] sak = p.has("sak") ? hexParam(p, "sak", 1) : new byte[] {0x20};
        if (sak.length != 1 || (sak[0] & 0x20) == 0) throw new Server.Failure("bad_params", "sak: 1 byte with the ISO-DEP bit (0x20)");
        byte[] ats;
        if (p.has("ats")) {
            byte[] full = hexParam(p, "ats", 33);
            if (full.length < 2 || (full[0] & 0xFF) != full.length) throw new Server.Failure("bad_params", "ats: TL first, TL equal to the length");
            ats = Arrays.copyOfRange(full, 1, full.length);
        } else {
            byte[] hist = p.has("historical") ? hexParam(p, "historical", 15) : new byte[0];
            ats = new byte[4 + hist.length];
            ats[0] = 0x78;
            ats[1] = (byte) 0x80;
            ats[2] = 0x70;
            ats[3] = 0x02;
            System.arraycopy(hist, 0, ats, 4, hist.length);
        }
        long timeout = Math.max(100, Math.min(60000, p.optLong("timeoutMs", 5000)));
        String line = hex(uid) + " " + (atqa == null ? atqa(uid) : hex(atqa)) + " " + hex(sak) + " isodep " + hex(ats);
        Card c = new Card(line, timeout);
        present(c, "listen " + c.gen + " " + line);
        return new JSONObject().put("id", c.id);
    }

    static JSONObject reader(JSONObject p) throws Exception {
        Reader r = new Reader();
        present(r, "poll " + r.gen);
        synchronized (lock) {
            return new JSONObject().put("id", r.id).put("listening", listening.contains("a"));
        }
    }

    static JSONObject respond(JSONObject p) throws Exception {
        String id = Limits.id(p, "id");
        long seq = p.optLong("seq", -1);
        byte[] data = b64Param(p, "data", MAX_APDU);
        synchronized (lock) {
            if (!(current instanceof Card) || !current.id.equals(id)) throw new Server.Failure("not_found", "no card " + id);
            Card c = (Card) current;
            if (c.pending == 0 || c.pending != seq) throw new Server.Failure("nothing_pending", "no APDU " + seq + " is waiting");
            c.pending = 0;
            write("data " + c.gen + " " + seq + (data.length == 0 ? "" : " " + hex(data)));
        }
        return new JSONObject();
    }

    static JSONObject transceive(JSONObject p) throws Exception {
        String id = p.has("id") ? Limits.id(p, "id") : null;
        byte[] apdu = b64Param(p, "data", MAX_APDU);
        if (apdu.length == 0) throw new Server.Failure("bad_params", "data must not be empty");
        long timeout = Math.max(1, Math.min(60000, p.optLong("timeoutMs", 5000)));
        synchronized (lock) {
            if (!(current instanceof Reader) || (id != null && !current.id.equals(id))) throw new Server.Failure("not_found", "no reader");
            Reader r = (Reader) current;
            if (!r.active) throw new Server.Failure("not_ready", "Android has not selected the reader's field yet");
            if (r.waiting != 0) throw new Server.Failure("busy", "another APDU is waiting for its response");
            long seq = ++r.seq;
            r.waiting = seq;
            r.response = null;
            write("data " + r.gen + " " + seq + " " + hex(apdu));
            long end = SystemClock.uptimeMillis() + timeout;
            try {
                for (;;) {
                    if (r.response != null) return new JSONObject().put("seq", seq).put("data", b64(r.response));
                    if (current != r || !r.active) throw new Server.Failure("not_ready", "the reader was deactivated");
                    long left = end - SystemClock.uptimeMillis();
                    if (left <= 0) throw new Server.Failure("timeout", "no response in " + timeout + " ms");
                    lock.wait(left);
                }
            } finally {
                r.waiting = 0;
                r.response = null;
            }
        }
    }

    static JSONObject remove(JSONObject p) throws Exception {
        String id = p.has("id") ? Limits.id(p, "id") : null;
        synchronized (lock) {
            if (current == null || (id != null && !current.id.equals(id))) throw new Server.Failure("not_found", "nothing to remove");
            drop("portal");
        }
        return new JSONObject();
    }

    private static void present(Remote r, String line) throws Server.Failure {
        synchronized (lock) {
            if (out == null) throw new Server.Failure("hal_unavailable", "the NFC HAL is not connected");
            if (current != null) drop("replaced");
            current = r;
            write(line);
        }
    }

    private static void drop(String reason) {
        Remote r = current;
        if (r == null) return;
        current = null;
        lock.notifyAll();
        if (out != null) write("gone " + r.gen);
        emit("nfc.removed", r, reason);
    }

    private static void write(String line) {
        if (out == null) return;
        try {
            out.write((line + "\n").getBytes(StandardCharsets.UTF_8));
            out.flush();
        } catch (IOException e) {
            Log.w(App.TAG, "nfc HAL write: " + e);
        }
    }

    private static void loop() {
        for (;;) {
            try (LocalSocket s = new LocalSocket()) {
                Sockets.connect(s, SOCKET, Sockets.ANY_SYSTEM_UID);
                synchronized (lock) {
                    out = s.getOutputStream();
                }
                BufferedReader in = new BufferedReader(new InputStreamReader(s.getInputStream(), StandardCharsets.UTF_8));
                String line;
                while ((line = in.readLine()) != null) handle(line);
            } catch (IOException e) {
                Log.d(App.TAG, "nfc HAL: " + e);
            } finally {
                synchronized (lock) {
                    out = null;
                    rf = "off";
                    if (current != null) {
                        Remote r = current;
                        current = null;
                        lock.notifyAll();
                        emit("nfc.removed", r, "hal");
                    }
                }
            }
            SystemClock.sleep(1000);
        }
    }

    private static void handle(String line) {
        String[] f = line.split(" ");
        try {
            synchronized (lock) {
                switch (f[0]) {
                    case "state":
                        if (f.length < 4) return;
                        rf = f[1];
                        polling = f[2].startsWith("poll=") ? f[2].substring(5) : "-";
                        listening = f[3].startsWith("listen=") ? f[3].substring(7) : "-";
                        break;
                    case "activated":
                        if (f.length < 2 || current == null || current.gen != Long.parseLong(f[1])) return;
                        current.active = true;
                        emit("nfc.activated", current, null);
                        lock.notifyAll();
                        return;
                    case "deactivated":
                        if (f.length < 4 || current == null || current.gen != Long.parseLong(f[1])) return;
                        current.active = false;
                        if (current instanceof Card) ((Card) current).pending = 0;
                        lock.notifyAll();
                        Server.emit("nfc.deactivated", new JSONObject().put("id", current.id).put("kind", current.kind()).put("type", f[2]).put("reason", f[3]));
                        return;
                    case "data":
                        if (f.length < 3 || current == null || current.gen != Long.parseLong(f[1])) return;
                        data(Long.parseLong(f[2]), f.length > 3 ? unhex(f[3]) : new byte[0]);
                        return;
                    case "error":
                        Log.w(App.TAG, "nfc HAL: " + line);
                        return;
                    default:
                        return;
                }
            }
            stateChanged();
        } catch (Exception e) {
            Log.w(App.TAG, "nfc line " + f[0] + ": " + e);
        }
    }

    private static void data(long seq, byte[] d) throws Exception {
        Remote r = current;
        if (r instanceof Tag) {
            Tag t = (Tag) r;
            String answer = "data " + t.gen + " " + seq + " " + hex(t.handle(d));
            if (t.writes(d)) timer.schedule(() -> answer(t, answer), WRITE_MS, TimeUnit.MILLISECONDS);
            else write(answer);
        } else if (r instanceof Card) {
            Card c = (Card) r;
            c.pending = seq;
            Server.emit("nfc.apdu", new JSONObject().put("id", c.id).put("seq", seq).put("data", b64(d)));
            timer.schedule(() -> expire(c, seq), c.timeoutMs, TimeUnit.MILLISECONDS);
        } else if (r instanceof Reader) {
            Reader rd = (Reader) r;
            if (rd.waiting != 0 && rd.waiting == seq) {
                rd.response = d;
                lock.notifyAll();
            }
        }
    }

    private static void answer(Tag t, String line) {
        synchronized (lock) {
            if (current == t) write(line);
        }
    }

    private static void expire(Card c, long seq) {
        synchronized (lock) {
            if (current != c || c.pending != seq) return;
            drop("timeout");
        }
    }

    private static void written(Tag t) {
        byte[] ndef;
        synchronized (lock) {
            t.dirty = false;
            ndef = t.ndef();
            if (ndef == null || Arrays.equals(ndef, t.lastNdef)) return;
            t.lastNdef = ndef;
        }
        try {
            Server.emit("nfc.tag.written", new JSONObject().put("id", t.id).put("ndef", b64(ndef)).put("records", records(ndef)));
        } catch (Exception e) {
            Log.w(App.TAG, "nfc written: " + e);
        }
    }

    private static void stateChanged() {
        try {
            boolean on = enabled();
            JSONObject s;
            synchronized (lock) {
                s = new JSONObject().put("enabled", on).put("polling", techs(polling)).put("listening", techs(listening));
                String k = s.toString();
                if (k.equals(lastState)) return;
                lastState = k;
            }
            Server.emit("nfc.state", s);
        } catch (Exception e) {
            Log.w(App.TAG, "nfc state: " + e);
        }
    }

    private static void emit(String event, Remote r, String reason) {
        try {
            JSONObject d = new JSONObject().put("id", r.id).put("kind", r.kind());
            if (reason != null) d.put("reason", reason);
            Server.emit(event, d);
        } catch (Exception e) {
            Log.w(App.TAG, "nfc event: " + e);
        }
    }

    private static JSONArray techs(String s) {
        JSONArray a = new JSONArray();
        if (s == null || s.equals("-")) return a;
        for (String t : s.split(",")) a.put(t);
        return a;
    }

    static byte[] ndefParam(JSONObject p) throws Exception {
        if (p.has("ndef") && p.has("records")) throw new Server.Failure("bad_params", "give ndef or records, not both");
        if (p.has("ndef")) {
            byte[] b = b64Param(p, "ndef", MAX_NDEF);
            try {
                new NdefMessage(b);
            } catch (Exception e) {
                throw new Server.Failure("bad_params", "ndef is not an NDEF message");
            }
            return b;
        }
        if (!p.has("records")) return null;
        JSONArray a = Limits.list(p, "records");
        if (a.length() == 0) throw new Server.Failure("bad_params", "records must not be empty");
        NdefRecord[] recs = new NdefRecord[a.length()];
        for (int i = 0; i < a.length(); i++) {
            JSONObject r = a.optJSONObject(i);
            if (r == null) throw new Server.Failure("bad_params", "records[" + i + "] must be an object");
            try {
                recs[i] = record(r);
            } catch (IllegalArgumentException e) {
                throw new Server.Failure("bad_params", "records[" + i + "]: " + e.getMessage());
            }
        }
        byte[] b = new NdefMessage(recs).toByteArray();
        if (b.length > MAX_NDEF) throw new Server.Failure("bad_params", "the NDEF message is larger than " + MAX_NDEF + " bytes");
        return b;
    }

    private static NdefRecord record(JSONObject r) throws Exception {
        if (r.has("uri")) return NdefRecord.createUri(Uri.parse(Limits.text(r, "uri")));
        if (r.has("text")) return NdefRecord.createTextRecord(r.optString("lang", "en"), Limits.text(r, "text"));
        if (r.has("mime")) return NdefRecord.createMime(Limits.text(r, "mime"), b64Param(r, "payload", MAX_NDEF));
        int tnf = r.optInt("tnf", -1);
        if (tnf < 0 || tnf > 7) throw new Server.Failure("bad_params", "a record needs uri, text, mime or tnf 0 to 7");
        byte[] type = r.optString("type", "").getBytes(StandardCharsets.US_ASCII);
        byte[] id = r.optString("recordId", "").getBytes(StandardCharsets.US_ASCII);
        byte[] payload = r.has("payload") ? b64Param(r, "payload", MAX_NDEF) : new byte[0];
        return new NdefRecord((short) tnf, type, id, payload);
    }

    static JSONArray records(byte[] ndef) {
        JSONArray a = new JSONArray();
        try {
            for (NdefRecord r : new NdefMessage(ndef).getRecords()) {
                if (a.length() >= Limits.LIST) break;
                JSONObject o = new JSONObject().put("tnf", r.getTnf())
                        .put("type", new String(r.getType(), StandardCharsets.US_ASCII))
                        .put("payload", b64(r.getPayload()));
                if (r.getId().length > 0) o.put("recordId", new String(r.getId(), StandardCharsets.US_ASCII));
                Uri u = r.toUri();
                if (u != null) o.put("uri", u.toString());
                a.put(o);
            }
        } catch (Exception e) {
            return new JSONArray();
        }
        return a;
    }

    private static JSONArray hceServices(Context c) {
        JSONArray a = new JSONArray();
        PackageManager pm = c.getPackageManager();
        List<ResolveInfo> list;
        try {
            list = pm.queryIntentServices(new Intent(HostApduService.SERVICE_INTERFACE), PackageManager.GET_META_DATA);
        } catch (RuntimeException e) {
            return a;
        }
        for (ResolveInfo ri : list) {
            if (a.length() >= MAX_HCE_SERVICES) break;
            ServiceInfo si = ri.serviceInfo;
            if (si == null) continue;
            try {
                JSONObject s = new JSONObject().put("package", si.packageName).put("service", si.name)
                        .put("label", String.valueOf(si.loadLabel(pm)));
                JSONArray aids = new JSONArray();
                JSONArray categories = new JSONArray();
                try (XmlResourceParser x = si.loadXmlMetaData(pm, HostApduService.SERVICE_META_DATA)) {
                    while (x != null && x.next() != XmlPullParser.END_DOCUMENT && aids.length() < MAX_AIDS) {
                        if (x.getEventType() != XmlPullParser.START_TAG) continue;
                        if ("aid-group".equals(x.getName())) {
                            String cat = x.getAttributeValue(ANDROID_NS, "category");
                            if (cat != null && cat.length() <= 32 && categories.length() < 8) categories.put(cat);
                        } else if ("aid-filter".equals(x.getName()) || "aid-prefix-filter".equals(x.getName())) {
                            String aid = x.getAttributeValue(ANDROID_NS, "name");
                            if (aid != null && aid.length() <= 34) aids.put(aid);
                        }
                    }
                }
                a.put(s.put("aids", aids).put("categories", categories));
            } catch (Exception e) {
                Log.d(App.TAG, "hce service " + si.packageName + ": " + e);
            }
        }
        return a;
    }

    static String atqa(byte[] uid) {
        return uid.length == 4 ? "0400" : uid.length == 7 ? "4400" : "8400";
    }

    static byte[] sw(int w) {
        return new byte[] {(byte) (w >> 8), (byte) w};
    }

    static byte[] hexParam(JSONObject p, String key, int max) throws Server.Failure {
        Object v = p.opt(key);
        if (!(v instanceof String)) throw new Server.Failure("bad_params", key + " must be a hex string");
        String s = ((String) v).replace(":", "");
        if (s.isEmpty() || s.length() % 2 != 0 || s.length() / 2 > max) throw new Server.Failure("bad_params", key + ": 1 to " + max + " bytes of hex");
        try {
            return unhex(s);
        } catch (IllegalArgumentException e) {
            throw new Server.Failure("bad_params", key + " must be a hex string");
        }
    }

    static byte[] b64Param(JSONObject p, String key, int max) throws Server.Failure {
        Object v = p.opt(key);
        if (!(v instanceof String)) throw new Server.Failure("bad_params", key + " must be base64");
        String s = (String) v;
        if (s.length() > (max + 2) / 3 * 4 + 4) throw new Server.Failure("bad_params", key + " is larger than " + max + " bytes");
        byte[] b;
        try {
            b = Base64.decode(s, Base64.DEFAULT);
        } catch (IllegalArgumentException e) {
            throw new Server.Failure("bad_params", key + " must be base64");
        }
        if (b.length > max) throw new Server.Failure("bad_params", key + " is larger than " + max + " bytes");
        return b;
    }

    static String b64(byte[] b) {
        return Base64.encodeToString(b, Base64.NO_WRAP);
    }

    static String hex(byte[] b) {
        StringBuilder s = new StringBuilder(b.length * 2);
        for (byte x : b) s.append(Character.forDigit((x >> 4) & 0xF, 16)).append(Character.forDigit(x & 0xF, 16));
        return s.toString();
    }

    static byte[] unhex(String s) {
        if (s.length() % 2 != 0) throw new IllegalArgumentException("odd hex");
        byte[] b = new byte[s.length() / 2];
        for (int i = 0; i < b.length; i++) {
            int h = Character.digit(s.charAt(2 * i), 16), l = Character.digit(s.charAt(2 * i + 1), 16);
            if (h < 0 || l < 0) throw new IllegalArgumentException("not hex");
            b[i] = (byte) (h << 4 | l);
        }
        return b;
    }
}
