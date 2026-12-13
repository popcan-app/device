import com.android.tools.smali.dexlib2.Opcode;
import com.android.tools.smali.dexlib2.dexbacked.DexBackedDexFile;
import com.android.tools.smali.dexlib2.iface.ClassDef;
import com.android.tools.smali.dexlib2.iface.Method;
import com.android.tools.smali.dexlib2.immutable.ImmutableClassDef;
import com.android.tools.smali.dexlib2.immutable.ImmutableDexFile;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethod;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethodImplementation;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction11n;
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
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.zip.CRC32;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;
import java.util.function.Function;
import java.util.zip.ZipOutputStream;

public final class Patch {
    static final String PACKAGE_INFO = "Landroid/content/pm/PackageInfo;";
    static final String SURFACE = "Landroid/view/SurfaceControl;";
    static final int ALLOW = 2;

    record Target(String type, String name, List<String> params, String ret, Function<Method, List<Method>> edit) {
        boolean matches(Method m) {
            return m.getName().equals(name) && Patch.params(m).equals(params) && m.getReturnType().equals(ret);
        }
    }

    static final List<Target> TARGETS = List.of(
            new Target("Lcom/android/server/pm/ComputerEngine;", "generatePackageInfo",
                    List.of("Lcom/android/server/pm/pkg/PackageStateInternal;", "J", "I"), PACKAGE_INFO, Patch::signatures),
            new Target("Lcom/android/server/wm/WindowState;", "getTouchOcclusionMode", List.of(), "I", Patch::allow),
            new Target("Lcom/android/server/wm/Dimmer$DimState;", "makeDimLayer", List.of(), SURFACE, Patch::trustedDim));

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
        Map<Target, Integer> found = new HashMap<>();
        int lowest = Integer.MAX_VALUE;
        for (String name : dexes) {
            byte[] b = entries.get(name);
            int version = version(b);
            if (version < 39 || version > 41) fail(name + ": dex version " + version);
            lowest = Math.min(lowest, version);
            DexBackedDexFile dex = DexBackedDexFile.fromInputStream(null, new ByteArrayInputStream(b));
            List<ClassDef> classes = new ArrayList<>();
            boolean changed = false;
            for (ClassDef c : dex.getClasses()) {
                List<Target> here = new ArrayList<>();
                for (Target t : TARGETS) if (t.type.equals(c.getType())) here.add(t);
                if (here.isEmpty()) {
                    classes.add(c);
                    continue;
                }
                List<Method> methods = new ArrayList<>();
                for (Method m : c.getMethods()) {
                    Target hit = null;
                    for (Target t : here) {
                        if (m.getName().equals(t.name + "Base")) fail(t.type + "->" + t.name + "Base exists already");
                        if (t.matches(m)) hit = t;
                    }
                    if (hit == null) {
                        methods.add(m);
                        continue;
                    }
                    found.merge(hit, 1, Integer::sum);
                    methods.addAll(hit.edit.apply(m));
                }
                changed = true;
                classes.add(new ImmutableClassDef(c.getType(), c.getAccessFlags(), c.getSuperclass(), c.getInterfaces(), c.getSourceFile(),
                        c.getAnnotations(), c.getFields(), methods));
            }
            if (!changed) continue;
            MemoryDataStore out = new MemoryDataStore();
            DexPool.writeTo(out, new ImmutableDexFile(dex.getOpcodes(), classes));
            byte[] written = out.getData();
            if (version(written) != version) fail(name + ": the rewritten dex has another version");
            entries.put(name, written);
            System.out.println("patched " + name);
        }
        for (Target t : TARGETS) {
            int n = found.getOrDefault(t, 0);
            if (n != 1) fail(t.type + "->" + t.name + t.params + t.ret + " found " + n + " times");
        }
        byte[] helper = Files.readAllBytes(Path.of(args[1]));
        if (version(helper) > lowest) fail("the helper dex is newer than the platform's");
        String added = dexName(dexes.size() + 1);
        entries.put(added, helper);
        write(args[2], entries, meta);
        System.out.println("helpers as " + added);
    }

    static Method renamed(Method m) {
        return new ImmutableMethod(m.getDefiningClass(), m.getName() + "Base", m.getParameters(), m.getReturnType(), m.getAccessFlags(),
                m.getAnnotations(), m.getHiddenApiRestrictions(), m.getImplementation());
    }

    static Method body(Method m, int registers, ImmutableInstruction... code) {
        return new ImmutableMethod(m.getDefiningClass(), m.getName(), m.getParameters(), m.getReturnType(), m.getAccessFlags(),
                Collections.emptySet(), Collections.emptySet(), new ImmutableMethodImplementation(registers, List.of(code), null, null));
    }

    static List<Method> signatures(Method m) {
        String engine = m.getDefiningClass();
        List<String> params = params(m);
        ImmutableMethodReference base = new ImmutableMethodReference(engine, m.getName() + "Base", params, PACKAGE_INFO);
        ImmutableMethodReference apply = new ImmutableMethodReference("Lcom/android/server/pm/SignatureOverride;", "apply",
                List.of(PACKAGE_INFO, "Lcom/android/server/pm/pkg/PackageState;", "I"), PACKAGE_INFO);
        return List.of(renamed(m), body(m, 6,
                new ImmutableInstruction3rc(Opcode.INVOKE_VIRTUAL_RANGE, 1, 5, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 3, 0, 2, 5, 0, 0, apply),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0)));
    }

    static List<Method> allow(Method m) {
        return List.of(body(m, 2,
                new ImmutableInstruction11n(Opcode.CONST_4, 0, ALLOW),
                new ImmutableInstruction11x(Opcode.RETURN, 0)));
    }

    static List<Method> trustedDim(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", List.of(), SURFACE);
        ImmutableMethodReference trusted = new ImmutableMethodReference("Lcom/android/server/wm/PopcanTouches;", "trusted", List.of(SURFACE), SURFACE);
        return List.of(renamed(m), body(m, 2,
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 1, 1, 0, 0, 0, 0, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 1, 0, 0, 0, 0, 0, trusted),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0)));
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
