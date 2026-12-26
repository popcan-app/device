import com.android.tools.smali.dexlib2.Opcode;
import com.android.tools.smali.dexlib2.dexbacked.DexBackedDexFile;
import com.android.tools.smali.dexlib2.iface.ClassDef;
import com.android.tools.smali.dexlib2.iface.Method;
import com.android.tools.smali.dexlib2.iface.MethodImplementation;
import com.android.tools.smali.dexlib2.iface.instruction.Instruction;
import com.android.tools.smali.dexlib2.iface.instruction.ReferenceInstruction;
import com.android.tools.smali.dexlib2.iface.instruction.formats.Instruction35c;
import com.android.tools.smali.dexlib2.iface.reference.MethodReference;
import com.android.tools.smali.dexlib2.immutable.ImmutableClassDef;
import com.android.tools.smali.dexlib2.immutable.ImmutableDexFile;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethod;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethodImplementation;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction35c;
import com.android.tools.smali.dexlib2.immutable.reference.ImmutableMethodReference;
import com.android.tools.smali.dexlib2.writer.io.MemoryDataStore;
import com.android.tools.smali.dexlib2.writer.pool.DexPool;
import java.io.ByteArrayInputStream;
import java.io.FileOutputStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Enumeration;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.zip.CRC32;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;
import java.util.zip.ZipOutputStream;

public final class Patch {
    static final String THREAD = "Lcom/android/providers/downloads/DownloadThread;";
    static final String NETWORK = "Landroid/net/Network;";
    static final String URL = "Ljava/net/URL;";
    static final String CONNECTION = "Ljava/net/URLConnection;";
    static final ImmutableMethodReference OPEN = new ImmutableMethodReference(
            "Lcom/android/providers/downloads/PopcanDownloads;", "open", List.of(NETWORK, URL), CONNECTION);

    static int replaced;

    public static void main(String[] args) throws Exception {
        if (args.length != 3) fail("usage: Patch DownloadProvider.apk helper.dex out.apk");
        Map<String, byte[]> entries = new LinkedHashMap<>();
        Map<String, ZipEntry> meta = new LinkedHashMap<>();
        try (ZipFile z = new ZipFile(args[0])) {
            for (Enumeration<? extends ZipEntry> e = z.entries(); e.hasMoreElements();) {
                ZipEntry ze = e.nextElement();
                String n = ze.getName();
                if (n.startsWith("META-INF/") && (n.endsWith(".SF") || n.endsWith(".RSA") || n.endsWith(".EC") || n.equals("META-INF/MANIFEST.MF"))) continue;
                entries.put(n, z.getInputStream(ze).readAllBytes());
                meta.put(n, ze);
            }
        }
        if (!entries.containsKey(dexName(1)) || entries.containsKey(dexName(2))) fail("not one classes.dex in the APK");
        byte[] stock = entries.get(dexName(1));
        int version = version(stock);
        if (version < 39 || version > 41) fail("dex version " + version);
        DexBackedDexFile dex = DexBackedDexFile.fromInputStream(null, new ByteArrayInputStream(stock));
        List<ClassDef> classes = new ArrayList<>();
        for (ClassDef c : dex.getClasses()) classes.add(c.getType().equals(THREAD) ? patch(c) : c);
        if (replaced != 1) fail("Network.openConnection replaced " + replaced + " times");
        MemoryDataStore out = new MemoryDataStore();
        DexPool.writeTo(out, new ImmutableDexFile(dex.getOpcodes(), classes));
        if (version(out.getData()) != version) fail("the rewritten classes.dex has another version");
        byte[] helper = Files.readAllBytes(Path.of(args[1]));
        if (version(helper) > version) fail("the helper dex is newer than the APK's");
        entries.put(dexName(1), out.getData());
        entries.put(dexName(2), helper);
        write(args[2], entries, meta);
    }

    static ClassDef patch(ClassDef c) {
        List<Method> methods = new ArrayList<>();
        for (Method m : c.getMethods()) {
            MethodImplementation body = m.getImplementation();
            if (body == null || !m.getName().equals("executeDownload")) {
                methods.add(m);
                continue;
            }
            List<Instruction> code = new ArrayList<>();
            for (Instruction i : body.getInstructions()) code.add(opens(i) ? open((Instruction35c) i) : i);
            methods.add(new ImmutableMethod(m.getDefiningClass(), m.getName(), m.getParameters(), m.getReturnType(), m.getAccessFlags(),
                    m.getAnnotations(), m.getHiddenApiRestrictions(),
                    new ImmutableMethodImplementation(body.getRegisterCount(), code, body.getTryBlocks(), body.getDebugItems())));
        }
        return new ImmutableClassDef(c.getType(), c.getAccessFlags(), c.getSuperclass(), c.getInterfaces(), c.getSourceFile(),
                c.getAnnotations(), c.getFields(), methods);
    }

    static boolean opens(Instruction i) {
        if (i.getOpcode() != Opcode.INVOKE_VIRTUAL) return false;
        MethodReference r = (MethodReference) ((ReferenceInstruction) i).getReference();
        return r.getDefiningClass().equals(NETWORK) && r.getName().equals("openConnection") && r.getParameterTypes().toString().equals("[" + URL + "]");
    }

    static Instruction open(Instruction35c i) {
        replaced++;
        return new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, i.getRegisterC(), i.getRegisterD(), 0, 0, 0, OPEN);
    }

    static void write(String path, Map<String, byte[]> entries, Map<String, ZipEntry> meta) throws Exception {
        long time = meta.values().iterator().next().getTime();
        try (ZipOutputStream z = new ZipOutputStream(new FileOutputStream(path))) {
            for (Map.Entry<String, byte[]> e : entries.entrySet()) {
                ZipEntry old = meta.get(e.getKey());
                ZipEntry ze = new ZipEntry(e.getKey());
                byte[] b = e.getValue();
                boolean stored = old == null || old.getMethod() == ZipEntry.STORED;
                ze.setMethod(stored ? ZipEntry.STORED : ZipEntry.DEFLATED);
                if (stored) {
                    CRC32 crc = new CRC32();
                    crc.update(b);
                    ze.setSize(b.length);
                    ze.setCompressedSize(b.length);
                    ze.setCrc(crc.getValue());
                }
                ze.setTime(old != null ? old.getTime() : time);
                z.putNextEntry(ze);
                z.write(b);
                z.closeEntry();
            }
        }
    }

    static String dexName(int i) {
        return i == 1 ? "classes.dex" : "classes" + i + ".dex";
    }

    static int version(byte[] b) {
        if (b.length < 8 || b[0] != 'd' || b[1] != 'e' || b[2] != 'x' || b[3] != '\n' || b[7] != 0) fail("not a dex file");
        return Integer.parseInt(new String(b, 4, 3));
    }

    static void fail(String message) {
        System.err.println("patch: " + message);
        System.exit(1);
    }
}
