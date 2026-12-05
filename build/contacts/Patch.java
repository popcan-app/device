import com.android.tools.smali.dexlib2.AccessFlags;
import com.android.tools.smali.dexlib2.Opcode;
import com.android.tools.smali.dexlib2.dexbacked.DexBackedDexFile;
import com.android.tools.smali.dexlib2.iface.ClassDef;
import com.android.tools.smali.dexlib2.iface.Method;
import com.android.tools.smali.dexlib2.iface.instruction.Instruction;
import com.android.tools.smali.dexlib2.immutable.ImmutableClassDef;
import com.android.tools.smali.dexlib2.immutable.ImmutableDexFile;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethod;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethodImplementation;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethodParameter;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction10x;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction11x;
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
import java.util.zip.ZipOutputStream;

public final class Patch {
    static final String PROVIDER = "Lcom/android/providers/contacts/ContactsProvider2;";
    static final String HELPER = "Lcom/android/providers/contacts/ContactsDatabaseHelper;";
    static final String CALLLOG = "Lcom/android/providers/contacts/CallLogProvider;";
    static final String VISIBILITY = "Lcom/android/providers/contacts/PopcanVisibility;";
    static final String DB = "Landroid/database/sqlite/SQLiteDatabase;";

    record Hook(String cls, String name, List<String> params, String ret, boolean add) {
        String key() {
            return cls + "->" + name + params + ret;
        }
    }

    static final String URI = "Landroid/net/Uri;";
    static final String STR = "Ljava/lang/String;";
    static final String STRS = "[Ljava/lang/String;";
    static final String VALUES = "Landroid/content/ContentValues;";
    static final String CURSOR = "Landroid/database/Cursor;";

    static final List<Hook> HOOKS = List.of(
            new Hook(PROVIDER, "onCreate", List.of(), "Z", false),
            new Hook(PROVIDER, "call", List.of(STR, STR, "Landroid/os/Bundle;"), "Landroid/os/Bundle;", false),
            new Hook(PROVIDER, "openAssetFileLocal", List.of(URI, STR), "Landroid/content/res/AssetFileDescriptor;", false),
            new Hook(PROVIDER, "query", List.of(URI, STRS, STR, STRS, STR, "Landroid/os/CancellationSignal;"), CURSOR, false),
            new Hook(PROVIDER, "insertInTransaction", List.of(URI, VALUES), URI, false),
            new Hook(PROVIDER, "updateInTransaction", List.of(URI, VALUES, STR, STRS), "I", false),
            new Hook(PROVIDER, "deleteInTransaction", List.of(URI, STR, STRS), "I", false),
            new Hook(PROVIDER, "updateRawContacts", List.of(VALUES, STR, STRS, "Z", "Z"), "I", false),
            new Hook(PROVIDER, "deleteRawContact", List.of("J", "J", "Z"), "I", false),
            new Hook(HELPER, "onOpen", List.of(DB), "V", false),
            new Hook(HELPER, "onConfigure", List.of(DB), "V", true),
            new Hook(CALLLOG, "query", List.of(URI, STRS, STR, STRS, STR), CURSOR, false));

    static boolean hooked(String type) {
        for (Hook h : HOOKS) if (h.cls.equals(type)) return true;
        return false;
    }

    public static void main(String[] args) throws Exception {
        if (args.length != 3) fail("usage: Patch ContactsProvider.apk helper.dex out.apk");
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
        List<String> dexes = new ArrayList<>();
        for (int i = 1; entries.containsKey(dexName(i)); i++) dexes.add(dexName(i));
        if (dexes.isEmpty()) fail("no classes.dex in the APK");
        Map<String, Integer> applied = new HashMap<>();
        int version = 0;
        for (String name : dexes) {
            byte[] b = entries.get(name);
            int v = version(b);
            if (v < 39 || v > 41) fail(name + ": dex version " + v);
            version = Math.max(version, v);
            DexBackedDexFile dex = DexBackedDexFile.fromInputStream(null, new ByteArrayInputStream(b));
            boolean touched = false;
            List<ClassDef> classes = new ArrayList<>();
            for (ClassDef c : dex.getClasses()) {
                if (!hooked(c.getType())) {
                    classes.add(c);
                    continue;
                }
                touched = true;
                classes.add(patch(c, applied));
            }
            if (!touched) continue;
            MemoryDataStore out = new MemoryDataStore();
            DexPool.writeTo(out, new ImmutableDexFile(dex.getOpcodes(), classes));
            byte[] written = out.getData();
            if (version(written) != v) fail("the rewritten " + name + " has another version");
            entries.put(name, written);
        }
        for (Hook h : HOOKS) {
            if (applied.getOrDefault(h.key(), 0) != 1) fail(h.key() + " applied " + applied.getOrDefault(h.key(), 0) + " times");
        }
        byte[] helper = Files.readAllBytes(Path.of(args[1]));
        if (version(helper) > version) fail("the helper dex is newer than the APK's");
        String added = dexName(dexes.size() + 1);
        entries.put(added, helper);
        write(args[2], entries, meta);
        System.out.println("patched " + HOOKS.size() + " methods, helper as " + added);
    }

    static ClassDef patch(ClassDef c, Map<String, Integer> applied) {
        List<Method> methods = new ArrayList<>();
        for (Method m : c.getMethods()) {
            Hook hook = null;
            for (Hook h : HOOKS) {
                if (h.cls.equals(c.getType()) && m.getName().equals(h.name) && params(m).equals(h.params) && m.getReturnType().equals(h.ret)) hook = h;
                if (h.cls.equals(c.getType()) && m.getName().equals(h.name + "Stock")) fail(h.key() + ": " + h.name + "Stock exists already");
            }
            if (hook == null) {
                methods.add(m);
                continue;
            }
            if (hook.add) fail(hook.key() + " exists already");
            if ((m.getAccessFlags() & (AccessFlags.STATIC.getValue() | AccessFlags.ABSTRACT.getValue())) != 0) fail(hook.key() + " is static or abstract");
            applied.merge(hook.key(), 1, Integer::sum);
            int flags = (m.getAccessFlags() & ~(AccessFlags.PRIVATE.getValue() | AccessFlags.PROTECTED.getValue())) | AccessFlags.PUBLIC.getValue();
            methods.add(new ImmutableMethod(m.getDefiningClass(), hook.name + "Stock", m.getParameters(), m.getReturnType(), flags,
                    m.getAnnotations(), m.getHiddenApiRestrictions(), m.getImplementation()));
            methods.add(wrapper(hook, m.getAccessFlags()));
        }
        for (Hook h : HOOKS) {
            if (!h.add || !h.cls.equals(c.getType())) continue;
            applied.merge(h.key(), 1, Integer::sum);
            methods.add(wrapper(h, AccessFlags.PUBLIC.getValue()));
        }
        return new ImmutableClassDef(c.getType(), c.getAccessFlags(), c.getSuperclass(), c.getInterfaces(), c.getSourceFile(),
                c.getAnnotations(), c.getFields(), methods);
    }

    static Method wrapper(Hook h, int flags) {
        int ins = 1;
        for (String p : h.params) ins += p.equals("J") || p.equals("D") ? 2 : 1;
        List<String> helperParams = new ArrayList<>();
        helperParams.add(h.cls);
        helperParams.addAll(h.params);
        ImmutableMethodReference target = new ImmutableMethodReference(VISIBILITY, h.name, helperParams, h.ret);
        List<Instruction> code = new ArrayList<>();
        code.add(new ImmutableInstruction3rc(Opcode.INVOKE_STATIC_RANGE, 1, ins, target));
        switch (h.ret) {
            case "V" -> code.add(new ImmutableInstruction10x(Opcode.RETURN_VOID));
            case "Z", "I" -> {
                code.add(new ImmutableInstruction11x(Opcode.MOVE_RESULT, 0));
                code.add(new ImmutableInstruction11x(Opcode.RETURN, 0));
            }
            default -> {
                if (!h.ret.startsWith("L")) fail(h.key() + ": unsupported return type");
                code.add(new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0));
                code.add(new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0));
            }
        }
        List<ImmutableMethodParameter> params = new ArrayList<>();
        for (String p : h.params) params.add(new ImmutableMethodParameter(p, Collections.emptySet(), null));
        return new ImmutableMethod(h.cls, h.name, params, h.ret, flags, Collections.emptySet(), Collections.emptySet(),
                new ImmutableMethodImplementation(ins + 1, code, null, null));
    }

    static List<String> params(Method m) {
        List<String> p = new ArrayList<>();
        for (CharSequence s : m.getParameterTypes()) p.add(s.toString());
        return p;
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
