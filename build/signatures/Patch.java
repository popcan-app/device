import com.android.tools.smali.dexlib2.Opcode;
import com.android.tools.smali.dexlib2.dexbacked.DexBackedDexFile;
import com.android.tools.smali.dexlib2.iface.ClassDef;
import com.android.tools.smali.dexlib2.iface.Method;
import com.android.tools.smali.dexlib2.immutable.ImmutableClassDef;
import com.android.tools.smali.dexlib2.immutable.ImmutableDexFile;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethod;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethodImplementation;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction11x;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction35c;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction3rc;
import com.android.tools.smali.dexlib2.immutable.reference.ImmutableMethodReference;
import com.android.tools.smali.dexlib2.writer.io.MemoryDataStore;
import com.android.tools.smali.dexlib2.writer.pool.DexPool;
import java.io.ByteArrayInputStream;
import java.io.FileOutputStream;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Enumeration;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.zip.CRC32;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;
import java.util.zip.ZipOutputStream;

public final class Patch {
    static final String ENGINE = "Lcom/android/server/pm/ComputerEngine;";
    static final String NAME = "generatePackageInfo";
    static final String BASE = "generatePackageInfoBase";
    static final List<String> PARAMS = List.of("Lcom/android/server/pm/pkg/PackageStateInternal;", "J", "I");
    static final String RETURN = "Landroid/content/pm/PackageInfo;";
    static final String HELPER = "Lcom/android/server/pm/SignatureOverride;";

    public static void main(String[] args) throws Exception {
        if (args.length != 3) fail("usage: Patch services.jar helper.dex out.jar");
        Map<String, byte[]> entries = new LinkedHashMap<>();
        Map<String, ZipEntry> meta = new LinkedHashMap<>();
        try (ZipFile z = new ZipFile(args[0])) {
            for (Enumeration<? extends ZipEntry> e = z.entries(); e.hasMoreElements();) {
                ZipEntry ze = e.nextElement();
                entries.put(ze.getName(), z.getInputStream(ze).readAllBytes());
                meta.put(ze.getName(), ze);
            }
        }
        List<String> dexes = new ArrayList<>();
        for (int i = 1; entries.containsKey(dexName(i)); i++) dexes.add(dexName(i));
        if (dexes.isEmpty()) fail("no classes.dex in the jar (stripped?)");
        String target = null;
        DexBackedDexFile dex = null;
        for (String name : dexes) {
            byte[] b = entries.get(name);
            int version = version(b);
            if (version < 39 || version > 41) fail(name + ": dex version " + version);
            DexBackedDexFile d = DexBackedDexFile.fromInputStream(null, new ByteArrayInputStream(b));
            for (ClassDef c : d.getClasses()) {
                if (!c.getType().equals(ENGINE)) continue;
                if (target != null) fail(ENGINE + " is in two dex files");
                target = name;
                dex = d;
            }
        }
        if (target == null) fail(ENGINE + " not found");
        List<ClassDef> classes = new ArrayList<>();
        int patched = 0;
        for (ClassDef c : dex.getClasses()) {
            if (!c.getType().equals(ENGINE)) {
                classes.add(c);
                continue;
            }
            List<Method> methods = new ArrayList<>();
            for (Method m : c.getMethods()) {
                if (m.getName().equals(BASE)) fail(BASE + " exists already");
                if (!m.getName().equals(NAME) || !params(m).equals(PARAMS) || !m.getReturnType().equals(RETURN)) {
                    methods.add(m);
                    continue;
                }
                patched++;
                methods.add(new ImmutableMethod(m.getDefiningClass(), BASE, m.getParameters(), m.getReturnType(), m.getAccessFlags(),
                        m.getAnnotations(), m.getHiddenApiRestrictions(), m.getImplementation()));
                methods.add(wrapper(m));
            }
            classes.add(new ImmutableClassDef(c.getType(), c.getAccessFlags(), c.getSuperclass(), c.getInterfaces(), c.getSourceFile(),
                    c.getAnnotations(), c.getFields(), methods));
        }
        if (patched != 1) fail(ENGINE + "->" + NAME + PARAMS + RETURN + " found " + patched + " times");
        MemoryDataStore out = new MemoryDataStore();
        DexPool.writeTo(out, new ImmutableDexFile(dex.getOpcodes(), classes));
        byte[] written = out.getData();
        if (version(written) != version(entries.get(target))) fail("the rewritten dex has another version");
        entries.put(target, written);
        byte[] helper = Files.readAllBytes(Path.of(args[1]));
        if (version(helper) > version(written)) fail("the helper dex is newer than the platform's");
        String added = dexName(dexes.size() + 1);
        entries.put(added, helper);
        write(args[2], entries, meta);
        System.out.println("patched " + ENGINE + "->" + NAME + " in " + target + ", helper as " + added);
    }

    static Method wrapper(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(ENGINE, BASE, PARAMS, RETURN);
        ImmutableMethodReference apply = new ImmutableMethodReference(HELPER, "apply",
                List.of(RETURN, "Lcom/android/server/pm/pkg/PackageState;", "I"), RETURN);
        ImmutableMethodImplementation impl = new ImmutableMethodImplementation(6, List.of(
                new ImmutableInstruction3rc(Opcode.INVOKE_VIRTUAL_RANGE, 1, 5, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 3, 0, 2, 5, 0, 0, apply),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0)), null, null);
        return new ImmutableMethod(m.getDefiningClass(), NAME, m.getParameters(), m.getReturnType(), m.getAccessFlags(), Collections.emptySet(), Collections.emptySet(), impl);
    }

    static List<String> params(Method m) {
        List<String> p = new ArrayList<>();
        for (CharSequence s : m.getParameterTypes()) p.add(s.toString());
        return p;
    }

    static void write(String path, Map<String, byte[]> entries, Map<String, ZipEntry> meta) throws Exception {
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
                ze.setTime(old != null ? old.getTime() : meta.values().iterator().next().getTime());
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
