import com.android.tools.smali.dexlib2.AccessFlags;
import com.android.tools.smali.dexlib2.Opcode;
import com.android.tools.smali.dexlib2.dexbacked.DexBackedDexFile;
import com.android.tools.smali.dexlib2.iface.ClassDef;
import com.android.tools.smali.dexlib2.iface.Field;
import com.android.tools.smali.dexlib2.iface.Method;
import com.android.tools.smali.dexlib2.iface.MethodImplementation;
import com.android.tools.smali.dexlib2.iface.instruction.Instruction;
import com.android.tools.smali.dexlib2.iface.instruction.ReferenceInstruction;
import com.android.tools.smali.dexlib2.iface.instruction.formats.Instruction35c;
import com.android.tools.smali.dexlib2.iface.reference.FieldReference;
import com.android.tools.smali.dexlib2.iface.reference.MethodReference;
import com.android.tools.smali.dexlib2.immutable.ImmutableClassDef;
import com.android.tools.smali.dexlib2.immutable.ImmutableDexFile;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethod;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethodImplementation;
import com.android.tools.smali.dexlib2.immutable.ImmutableMethodParameter;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction10x;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction11n;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction11x;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction21s;
import com.android.tools.smali.dexlib2.immutable.instruction.ImmutableInstruction21t;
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
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.function.Function;
import java.util.function.Predicate;
import java.util.zip.CRC32;
import java.util.zip.ZipEntry;
import java.util.zip.ZipFile;
import java.util.zip.ZipOutputStream;

public final class Patch {
    static final String PACKAGE_INFO = "Landroid/content/pm/PackageInfo;";
    static final String SURFACE = "Landroid/view/SurfaceControl;";
    static final String DISPLAY_INFO = "Lcom/android/server/display/DisplayDeviceInfo;";
    static final String USER_BUILDER = "Lcom/android/server/pm/UserTypeDetails$Builder;";
    static final String BUNDLE = "Landroid/os/Bundle;";
    static final String LOCATION = "Landroid/location/Location;";
    static final String LAST_LOC_REQ = "Landroid/location/LastLocationRequest;";
    static final String SYSTEM_SERVICE = "Lcom/android/server/SystemService;";
    static final String SYSTEM_SERVICE_MANAGER = "Lcom/android/server/SystemServiceManager;";
    static final String TELEPHONY_REGISTRY = "Lcom/android/server/TelephonyRegistry;";
    static final String PMS = "Lcom/android/server/pm/PackageManagerService;";
    static final String POPCAN_SERVICES = "Lcom/android/server/pm/PopcanServices;";
    static final String PARSED = "Lcom/android/internal/pm/parsing/pkg/ParsedPackage;";
    static final String SESSION_PARAMS = "Landroid/content/pm/PackageInstaller$SessionParams;";
    static final String VOLUME = "Lcom/android/server/storage/ImmutableVolumeInfo;";
    static final String POPCAN_STORAGE = "Lcom/android/server/storage/PopcanStorage;";
    static final String STORAGE_CONNECTION = "Lcom/android/server/storage/StorageUserConnection;";
    static final String FREEZER = "Lcom/android/server/am/Freezer;";
    static final int ALLOW = 2;

    static final Set<String> OBJECT = Set.of("<init>", "equals", "getClass", "hashCode", "notify", "notifyAll", "toString", "wait");

    record Target(String type, String name, List<String> params, String ret, Function<Method, List<Method>> edit) {
        boolean matches(Method m) {
            return m.getName().equals(name) && Patch.params(m).equals(params) && m.getReturnType().equals(ret);
        }
    }

    record StubSpec(String generated, String stubSuper, String handlerClass) {}

    static final List<Target> TARGETS = List.of(
            new Target("Lcom/android/server/pm/ComputerEngine;", "generatePackageInfo",
                    List.of("Lcom/android/server/pm/pkg/PackageStateInternal;", "J", "I"), PACKAGE_INFO, Patch::signatures),
            new Target("Lcom/android/server/pm/ScanPackageUtils;", "applyPolicy",
                    List.of(PARSED, "I", "Lcom/android/server/pm/pkg/AndroidPackage;", "Z"), "V", Patch::servicesScanned),
            new Target(PMS, "systemReady", List.of(), "V", Patch::servicesReady),
            new Target(PMS, "setEnabledSettings",
                    List.of("Ljava/util/List;", "I", "Ljava/lang/String;"), "V", Patch::servicesEnabled),
            new Target("Lcom/android/server/pm/PackageInstallerService;", "createSessionInternal",
                    List.of(SESSION_PARAMS, "Ljava/lang/String;", "Ljava/lang/String;", "I", "I"), "I", Patch::sessionCreated),
            new Target("Lcom/android/server/wm/WindowState;", "getTouchOcclusionMode", List.of(), "I", m -> constant(m, ALLOW)),
            new Target(FREEZER, "freezeBinder", List.of("I", "Z", "I"), "I", m -> constant(m, 0)),
            new Target(FREEZER, "getBinderFreezeInfo", List.of("I"), "I", m -> constant(m, 0)),
            new Target(FREEZER, "isFreezerSupported", List.of(), "Z", m -> constant(m, 0)),
            new Target("Lcom/android/server/wm/Dimmer$DimState;", "makeDimLayer", List.of(), SURFACE, Patch::trustedDim),
            new Target("Lcom/android/server/display/VirtualDisplayAdapter$VirtualDisplayDevice;", "getDisplayDeviceInfoLocked",
                    List.of(), DISPLAY_INFO, Patch::keepDisplayOn),
            new Target("Lcom/android/server/pm/UserTypeFactory;", "getDefaultTypeProfileClone",
                    List.of(), USER_BUILDER, Patch::cloneProfile),
            new Target("Lcom/android/server/pm/UserManagerService;", "getApplicationRestrictionsForUser",
                    List.of("Ljava/lang/String;", "I"), BUNDLE, Patch::browserPolicies),
            new Target("Lcom/android/server/clipboard/ClipboardService;", "getIntendingUserId",
                    List.of("Ljava/lang/String;", "I"), "I", Patch::clipboardUser),
            new Target("Lcom/android/server/clipboard/ClipboardService;", "getRelatedProfiles",
                    List.of("I"), "Ljava/util/List;", Patch::clipboardProfiles),
            new Target("Lcom/android/server/clipboard/ClipboardService;", "clipboardAccessAllowed",
                    List.of("I", "Ljava/lang/String;", "Ljava/lang/String;", "I", "I", "I", "Z"), "Z", Patch::clipboardAccess),
            new Target("Lcom/android/server/clipboard/ClipboardService;", "addActiveOwnerLocked",
                    List.of("I", "I", "Ljava/lang/String;"), "V", Patch::clipboardOwner),
            new Target("Lcom/android/server/location/LocationManagerService;", "getLastLocation",
                    List.of("Ljava/lang/String;", LAST_LOC_REQ, "Ljava/lang/String;", "Ljava/lang/String;"), LOCATION, Patch::callerLocation),
            new Target(SYSTEM_SERVICE_MANAGER, "startServiceFromJar",
                    List.of("Ljava/lang/String;", "Ljava/lang/String;"), SYSTEM_SERVICE, Patch::startServiceFromJar),
            new Target(TELEPHONY_REGISTRY, "systemRunning",
                    List.of(), "V", Patch::telephonyRunning),
            new Target("Lcom/android/server/print/PrintManagerService$PrintManagerImpl;", "handleUserUnlocked",
                    List.of("I"), "V", Patch::nothing),
            new Target("Lcom/android/server/print/UserState;", "prunePrintServices", List.of(), "V", Patch::nothing),
            new Target("Lcom/android/server/storage/StorageSessionController;", "onUnlockUser",
                    List.of("I"), "V", Patch::shareStorage),
            new Target("Lcom/android/server/StorageManagerService;", "onUserStopped",
                    List.of("I"), "V", Patch::quietStorage),
            new Target("Lcom/android/server/storage/StorageSessionController;", "notifyVolumeStateChanged",
                    List.of(VOLUME), "V", Patch::storageState),
            new Target("Lcom/android/server/storage/StorageSessionController;", "onVolumeRemove",
                    List.of(VOLUME), STORAGE_CONNECTION, Patch::endStorageSession));

    static final List<StubSpec> STUBS = List.of(
            new StubSpec("Lcom/android/server/PopcanBluetoothManagerStub;",
                    "Landroid/bluetooth/IBluetoothManager$Stub;", "Lcom/android/server/PopcanBluetooth$ManagerHandlers;"),
            new StubSpec("Lcom/android/server/PopcanBluetoothAdapterStub;",
                    "Landroid/bluetooth/IBluetooth$Stub;", "Lcom/android/server/PopcanBluetooth$AdapterHandlers;"),
            new StubSpec("Lcom/android/server/PopcanBluetoothScanStub;",
                    "Landroid/bluetooth/IBluetoothScan$Stub;", "Lcom/android/server/PopcanBluetooth$ScanHandlers;"),
            new StubSpec("Lcom/android/server/PopcanBluetoothGattStub;",
                    "Landroid/bluetooth/IBluetoothGatt$Stub;", null),
            new StubSpec("Lcom/android/server/PopcanTelephonyStub;",
                    "Lcom/android/internal/telephony/ITelephony$Stub;", "Lcom/android/server/PopcanTelephony$PhoneHandlers;"),
            new StubSpec("Lcom/android/server/PopcanSubStub;",
                    "Lcom/android/internal/telephony/ISub$Stub;", "Lcom/android/server/PopcanTelephony$SubHandlers;"),
            new StubSpec("Lcom/android/server/PopcanPhoneSubInfoStub;",
                    "Lcom/android/internal/telephony/IPhoneSubInfo$Stub;", "Lcom/android/server/PopcanTelephony$InfoHandlers;"));

    public static void main(String[] args) throws Exception {
        if (args.length < 4) fail("usage: Patch services.jar helper.dex out.jar framework.jar...");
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
        byte[] helperRaw = Files.readAllBytes(Path.of(args[1]));
        byte[] helper = appendStubs(helperRaw, args);
        if (version(helper) > lowest) fail("the helper dex is newer than the platform's");
        String added = dexName(dexes.size() + 1);
        entries.put(added, helper);
        Map<String, ClassDef> platform = framework(args);
        for (int i = 1; entries.containsKey(dexName(i)); i++) addClasses(platform, entries.get(dexName(i)));
        checkReferences(helper, platform);
        write(args[2], entries, meta);
        System.out.println("helpers as " + added);
    }

    static Map<String, ClassDef> framework(String[] args) throws Exception {
        Map<String, ClassDef> classes = new HashMap<>();
        for (int i = 3; i < args.length; i++) {
            try (ZipFile z = new ZipFile(args[i])) {
                for (Enumeration<? extends ZipEntry> e = z.entries(); e.hasMoreElements();) {
                    ZipEntry ze = e.nextElement();
                    if (ze.getName().endsWith(".dex")) addClasses(classes, z.getInputStream(ze).readAllBytes());
                }
            }
        }
        return classes;
    }

    static void addClasses(Map<String, ClassDef> classes, byte[] dex) throws Exception {
        for (ClassDef c : DexBackedDexFile.fromInputStream(null, new ByteArrayInputStream(dex)).getClasses()) classes.putIfAbsent(c.getType(), c);
    }

    static void checkReferences(byte[] helper, Map<String, ClassDef> platform) throws Exception {
        Set<String> missing = new HashSet<>();
        for (ClassDef c : DexBackedDexFile.fromInputStream(null, new ByteArrayInputStream(helper)).getClasses()) {
            for (Method m : c.getMethods()) {
                if (m.getImplementation() == null) continue;
                for (Instruction i : m.getImplementation().getInstructions()) {
                    if (!(i instanceof ReferenceInstruction r)) continue;
                    if (r.getReference() instanceof MethodReference called) {
                        String name = called.getName() + called.getParameterTypes() + called.getReturnType();
                        if (OBJECT.contains(called.getName())) continue;
                        if (!has(platform, called.getDefiningClass(), d -> {
                            for (Method x : d.getMethods()) if (name.equals(x.getName() + x.getParameterTypes() + x.getReturnType())) return true;
                            return false;
                        })) missing.add(called.getDefiningClass() + "->" + name);
                    } else if (r.getReference() instanceof FieldReference used) {
                        if (!has(platform, used.getDefiningClass(), d -> {
                            for (Field x : d.getFields()) if (used.getName().equals(x.getName()) && used.getType().equals(x.getType())) return true;
                            return false;
                        })) missing.add(used.getDefiningClass() + "->" + used.getName());
                    }
                }
            }
        }
        if (!missing.isEmpty()) fail("the helpers use what the platform doesn't have: " + missing);
    }

    static boolean has(Map<String, ClassDef> platform, String type, Predicate<ClassDef> member) {
        ClassDef c = platform.get(type);
        if (c == null) return !type.equals("Ljava/lang/Object;");
        if (member.test(c)) return true;
        for (String i : c.getInterfaces()) if (has(platform, i, member)) return true;
        return c.getSuperclass() != null && has(platform, c.getSuperclass(), member);
    }

    static byte[] appendStubs(byte[] helperRaw, String[] args) throws Exception {
        Map<String, ClassDef> framework = framework(args);
        DexBackedDexFile helperDex = DexBackedDexFile.fromInputStream(null, new ByteArrayInputStream(helperRaw));
        Map<String, ClassDef> helpers = new HashMap<>();
        List<ClassDef> classes = new ArrayList<>();
        for (ClassDef c : helperDex.getClasses()) {
            classes.add(c);
            helpers.put(c.getType(), c);
        }
        for (StubSpec spec : STUBS) {
            classes.add(generateStub(spec, framework, helpers));
        }
        MemoryDataStore out = new MemoryDataStore();
        DexPool.writeTo(out, new ImmutableDexFile(helperDex.getOpcodes(), classes));
        return out.getData();
    }

    static ClassDef generateStub(StubSpec spec, Map<String, ClassDef> framework, Map<String, ClassDef> helpers) {
        ClassDef superDef = framework.get(spec.stubSuper);
        if (superDef == null) fail("missing stub superclass " + spec.stubSuper);
        Set<String> concrete = new HashSet<>();
        for (Method m : superDef.getMethods()) {
            if ((m.getAccessFlags() & AccessFlags.ABSTRACT.getValue()) == 0) concrete.add(sig(m));
        }
        Map<String, Method> handlerMethods = new LinkedHashMap<>();
        if (spec.handlerClass != null) {
            ClassDef hc = helpers.get(spec.handlerClass);
            if (hc == null) fail("missing handler class " + spec.handlerClass);
            for (Method m : hc.getMethods()) {
                if ((m.getAccessFlags() & AccessFlags.PUBLIC.getValue()) != 0
                        && (m.getAccessFlags() & AccessFlags.STATIC.getValue()) != 0
                        && !"<clinit>".equals(m.getName())) {
                    handlerMethods.put(sig(m), m);
                }
            }
        }
        Set<String> seen = new HashSet<>(concrete);
        Set<String> matched = new HashSet<>();
        List<Method> toEmit = new ArrayList<>();
        List<String> queue = new ArrayList<>(superDef.getInterfaces());
        while (!queue.isEmpty()) {
            String ifaceType = queue.remove(0);
            ClassDef iface = framework.get(ifaceType);
            if (iface == null) continue;
            queue.addAll(iface.getInterfaces());
            for (Method m : iface.getVirtualMethods()) {
                String s = sig(m);
                if (seen.add(s)) toEmit.add(m);
            }
        }
        List<Method> methods = new ArrayList<>();
        ImmutableMethodReference superInit = new ImmutableMethodReference(spec.stubSuper, "<init>", List.of(), "V");
        methods.add(new ImmutableMethod(spec.generated, "<init>", List.of(), "V",
                AccessFlags.PUBLIC.getValue() | AccessFlags.CONSTRUCTOR.getValue(),
                Collections.emptySet(), Collections.emptySet(),
                new ImmutableMethodImplementation(1, List.of(
                        new ImmutableInstruction35c(Opcode.INVOKE_DIRECT, 1, 0, 0, 0, 0, 0, superInit),
                        new ImmutableInstruction10x(Opcode.RETURN_VOID)), null, null)));
        for (Method m : toEmit) {
            String s = sig(m);
            Method h = handlerMethods.get(s);
            if (h != null) matched.add(s);
            methods.add(emitMethod(spec.generated, m, h != null ? spec.handlerClass : null));
        }
        for (String hSig : handlerMethods.keySet()) {
            if (!matched.contains(hSig)) fail("unmatched handler " + spec.handlerClass + "->" + hSig);
        }
        return new ImmutableClassDef(spec.generated, AccessFlags.PUBLIC.getValue() | AccessFlags.FINAL.getValue(),
                spec.stubSuper, Collections.emptyList(), null, Collections.emptySet(), Collections.emptyList(), methods);
    }

    static Method emitMethod(String owner, Method ifaceMethod, String handlerClass) {
        List<String> pTypes = params(ifaceMethod);
        List<ImmutableMethodParameter> mp = new ArrayList<>(pTypes.size());
        int paramRegs = 0;
        for (String pt : pTypes) {
            mp.add(new ImmutableMethodParameter(pt, Collections.emptySet(), null));
            paramRegs += "J".equals(pt) || "D".equals(pt) ? 2 : 1;
        }
        int ins = 1 + paramRegs;
        String ret = ifaceMethod.getReturnType();
        int regs = Math.max(("J".equals(ret) || "D".equals(ret)) ? 2 : 1, ins);
        List<ImmutableInstruction> code = new ArrayList<>();
        if (handlerClass != null) {
            ImmutableMethodReference ref = new ImmutableMethodReference(handlerClass, ifaceMethod.getName(), pTypes, ret);
            int firstArg = regs - ins + 1;
            if (paramRegs <= 5) {
                int[] r = new int[5];
                for (int i = 0; i < paramRegs; i++) r[i] = firstArg + i;
                code.add(new ImmutableInstruction35c(Opcode.INVOKE_STATIC, paramRegs, r[0], r[1], r[2], r[3], r[4], ref));
            } else {
                code.add(new ImmutableInstruction3rc(Opcode.INVOKE_STATIC_RANGE, firstArg, paramRegs, ref));
            }
            if ("V".equals(ret)) {
                code.add(new ImmutableInstruction10x(Opcode.RETURN_VOID));
            } else if ("J".equals(ret) || "D".equals(ret)) {
                code.add(new ImmutableInstruction11x(Opcode.MOVE_RESULT_WIDE, 0));
                code.add(new ImmutableInstruction11x(Opcode.RETURN_WIDE, 0));
            } else if (ret.startsWith("L") || ret.startsWith("[")) {
                code.add(new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0));
                code.add(new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0));
            } else {
                code.add(new ImmutableInstruction11x(Opcode.MOVE_RESULT, 0));
                code.add(new ImmutableInstruction11x(Opcode.RETURN, 0));
            }
        } else {
            if ("V".equals(ret)) {
                code.add(new ImmutableInstruction10x(Opcode.RETURN_VOID));
            } else if ("J".equals(ret) || "D".equals(ret)) {
                code.add(new ImmutableInstruction21s(Opcode.CONST_WIDE_16, 0, 0));
                code.add(new ImmutableInstruction11x(Opcode.RETURN_WIDE, 0));
            } else if ("Ljava/util/List;".equals(ret)) {
                ImmutableMethodReference emptyList = new ImmutableMethodReference("Ljava/util/Collections;", "emptyList", List.of(), "Ljava/util/List;");
                code.add(new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 0, 0, 0, 0, 0, 0, emptyList));
                code.add(new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0));
                code.add(new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0));
            } else if ("Ljava/util/Map;".equals(ret)) {
                ImmutableMethodReference emptyMap = new ImmutableMethodReference("Ljava/util/Collections;", "emptyMap", List.of(), "Ljava/util/Map;");
                code.add(new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 0, 0, 0, 0, 0, 0, emptyMap));
                code.add(new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0));
                code.add(new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0));
            } else if (ret.startsWith("L") || ret.startsWith("[")) {
                code.add(new ImmutableInstruction11n(Opcode.CONST_4, 0, 0));
                code.add(new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0));
            } else {
                code.add(new ImmutableInstruction11n(Opcode.CONST_4, 0, 0));
                code.add(new ImmutableInstruction11x(Opcode.RETURN, 0));
            }
        }
        return new ImmutableMethod(owner, ifaceMethod.getName(), mp, ret, AccessFlags.PUBLIC.getValue(),
                Collections.emptySet(), Collections.emptySet(), new ImmutableMethodImplementation(regs, code, null, null));
    }

    static String sig(Method m) {
        return m.getName() + "(" + String.join("", params(m)) + ")" + m.getReturnType();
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

    static List<Method> constant(Method m, int value) {
        int registers = 2;
        for (String p : params(m)) registers += "J".equals(p) || "D".equals(p) ? 2 : 1;
        return List.of(body(m, registers,
                new ImmutableInstruction11n(Opcode.CONST_4, 0, value),
                new ImmutableInstruction11x(Opcode.RETURN, 0)));
    }

    static List<Method> nothing(Method m) {
        return List.of(body(m, 1 + params(m).size(), new ImmutableInstruction10x(Opcode.RETURN_VOID)));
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

    static List<Method> keepDisplayOn(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", List.of(), DISPLAY_INFO);
        ImmutableMethodReference keepOn = new ImmutableMethodReference("Lcom/android/server/display/PopcanDisplays;", "keepOn",
                List.of(DISPLAY_INFO), DISPLAY_INFO);
        return List.of(renamed(m), body(m, 2,
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 1, 1, 0, 0, 0, 0, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 1, 0, 0, 0, 0, 0, keepOn),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0)));
    }

    static List<Method> cloneProfile(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", List.of(), USER_BUILDER);
        ImmutableMethodReference hook = new ImmutableMethodReference("Lcom/android/server/pm/PopcanProfiles;", "cloneBuilder",
                List.of(USER_BUILDER), USER_BUILDER);
        return List.of(renamed(m), body(m, 1,
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 0, 0, 0, 0, 0, 0, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 1, 0, 0, 0, 0, 0, hook),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0)));
    }

    static List<Method> browserPolicies(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", params(m), BUNDLE);
        ImmutableMethodReference hook = new ImmutableMethodReference("Lcom/android/server/pm/PopcanBrowser;", "restrictions",
                List.of(BUNDLE, "Ljava/lang/String;"), BUNDLE);
        return List.of(renamed(m), body(m, 4,
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 3, 1, 2, 3, 0, 0, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, 0, 2, 0, 0, 0, hook),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0)));
    }

    static List<Method> clipboardUser(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base",
                List.of("Ljava/lang/String;", "I"), "I");
        ImmutableMethodReference hook = new ImmutableMethodReference("Lcom/android/server/clipboard/PopcanClipboard;", "intendingUser",
                List.of("I", "I"), "I");
        return List.of(renamed(m), body(m, 4,
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 3, 1, 2, 3, 0, 0, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, 0, 3, 0, 0, 0, hook),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT, 0),
                new ImmutableInstruction11x(Opcode.RETURN, 0)));
    }

    static List<Method> clipboardProfiles(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base",
                List.of("I"), "Ljava/util/List;");
        ImmutableMethodReference hook = new ImmutableMethodReference("Lcom/android/server/clipboard/PopcanClipboard;", "relatedProfiles",
                List.of("Ljava/util/List;", "I"), "Ljava/util/List;");
        return List.of(renamed(m), body(m, 3,
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 2, 1, 2, 0, 0, 0, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, 0, 2, 0, 0, 0, hook),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0)));
    }

    static List<Method> clipboardAccess(Method m) {
        List<String> params = params(m);
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", params, "Z");
        ImmutableMethodReference allow = new ImmutableMethodReference("Lcom/android/server/clipboard/PopcanClipboard;", "allowCrossUser",
                List.of("Ljava/lang/String;", "I"), "Z");
        return List.of(renamed(m), body(m, 9,
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, 3, 5, 0, 0, 0, allow),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT, 0),
                new ImmutableInstruction21t(Opcode.IF_EQZ, 0, 3),
                new ImmutableInstruction11x(Opcode.RETURN, 0),
                new ImmutableInstruction3rc(Opcode.INVOKE_VIRTUAL_RANGE, 1, 8, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT, 0),
                new ImmutableInstruction11x(Opcode.RETURN, 0)));
    }

    static List<Method> clipboardOwner(Method m) {
        List<String> params = params(m);
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", params, "V");
        ImmutableMethodReference allow = new ImmutableMethodReference("Lcom/android/server/clipboard/PopcanClipboard;", "allowCrossUser",
                List.of("Ljava/lang/String;", "I"), "Z");
        return List.of(renamed(m), body(m, 5,
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, 4, 2, 0, 0, 0, allow),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT, 0),
                new ImmutableInstruction21t(Opcode.IF_EQZ, 0, 3),
                new ImmutableInstruction10x(Opcode.RETURN_VOID),
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 4, 1, 2, 3, 4, 0, base),
                new ImmutableInstruction10x(Opcode.RETURN_VOID)));
    }

    static List<Method> callerLocation(Method m) {
        List<String> params = params(m);
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", params, LOCATION);
        ImmutableMethodReference hook = new ImmutableMethodReference("Lcom/android/server/location/PopcanLocation;", "forCaller",
                List.of(LOCATION, "Ljava/lang/String;"), LOCATION);
        return List.of(renamed(m), body(m, 6,
                new ImmutableInstruction3rc(Opcode.INVOKE_VIRTUAL_RANGE, 1, 5, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, 0, 2, 0, 0, 0, hook),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0)));
    }

    static List<Method> startServiceFromJar(Method m) {
        List<String> params = params(m);
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", params, SYSTEM_SERVICE);
        ImmutableMethodReference hook = new ImmutableMethodReference("Lcom/android/server/PopcanBluetooth;", "tryStart",
                List.of(SYSTEM_SERVICE_MANAGER, "Ljava/lang/String;"), SYSTEM_SERVICE);
        return List.of(renamed(m), body(m, 4,
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, 1, 2, 0, 0, 0, hook),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction21t(Opcode.IF_EQZ, 0, 3),
                new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 3, 1, 2, 3, 0, 0, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT_OBJECT, 0),
                new ImmutableInstruction11x(Opcode.RETURN_OBJECT, 0)));
    }

    static List<Method> telephonyRunning(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", List.of(), "V");
        ImmutableMethodReference hook = new ImmutableMethodReference("Lcom/android/server/PopcanTelephony;", "onTelephonyRegistryRunning",
                List.of(TELEPHONY_REGISTRY), "V");
        return List.of(renamed(m), body(m, 2,
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 1, 1, 0, 0, 0, 0, base),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 1, 1, 0, 0, 0, 0, hook),
                new ImmutableInstruction10x(Opcode.RETURN_VOID)));
    }

    static List<Method> servicesScanned(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", params(m), "V");
        ImmutableMethodReference hook = new ImmutableMethodReference(POPCAN_SERVICES, "scanned", List.of(PARSED), "V");
        return List.of(renamed(m), body(m, 4,
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 4, 0, 1, 2, 3, 0, base),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 1, 0, 0, 0, 0, 0, hook),
                new ImmutableInstruction10x(Opcode.RETURN_VOID)));
    }

    static List<Method> servicesReady(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", List.of(), "V");
        ImmutableMethodReference hook = new ImmutableMethodReference(POPCAN_SERVICES, "ready", List.of(), "V");
        return List.of(renamed(m), body(m, 1,
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 1, 0, 0, 0, 0, 0, base),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 0, 0, 0, 0, 0, 0, hook),
                new ImmutableInstruction10x(Opcode.RETURN_VOID)));
    }

    static List<Method> servicesEnabled(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", params(m), "V");
        ImmutableMethodReference hook = new ImmutableMethodReference(POPCAN_SERVICES, "ignores", List.of("Ljava/util/List;"), "Z");
        return List.of(renamed(m), body(m, 5,
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 1, 2, 0, 0, 0, 0, hook),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT, 0),
                new ImmutableInstruction21t(Opcode.IF_EQZ, 0, 3),
                new ImmutableInstruction10x(Opcode.RETURN_VOID),
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 4, 1, 2, 3, 4, 0, base),
                new ImmutableInstruction10x(Opcode.RETURN_VOID)));
    }

    static List<Method> sessionCreated(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", params(m), "I");
        ImmutableMethodReference hook = new ImmutableMethodReference("Lcom/android/server/pm/PopcanInstalls;", "created", List.of(SESSION_PARAMS, "I"), "V");
        return List.of(renamed(m), body(m, 7,
                new ImmutableInstruction3rc(Opcode.INVOKE_VIRTUAL_RANGE, 1, 6, base),
                new ImmutableInstruction11x(Opcode.MOVE_RESULT, 0),
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, 2, 5, 0, 0, 0, hook),
                new ImmutableInstruction11x(Opcode.RETURN, 0)));
    }

    static List<Method> shareStorage(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", List.of("I"), "V");
        ImmutableMethodReference hook = new ImmutableMethodReference(POPCAN_STORAGE, "unlocking", List.of("I"), "V");
        return List.of(renamed(m), body(m, 2,
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 1, 1, 0, 0, 0, 0, hook),
                new ImmutableInstruction35c(Opcode.INVOKE_VIRTUAL, 2, 0, 1, 0, 0, 0, base),
                new ImmutableInstruction10x(Opcode.RETURN_VOID)));
    }

    static List<Method> quietStorage(Method m) {
        ImmutableMethodReference base = new ImmutableMethodReference(m.getDefiningClass(), m.getName() + "Base", List.of("I"), "V");
        ImmutableMethodReference hook = new ImmutableMethodReference(POPCAN_STORAGE, "stopping", List.of("I"), "V");
        Opcode call = AccessFlags.PRIVATE.isSet(m.getAccessFlags()) ? Opcode.INVOKE_DIRECT : Opcode.INVOKE_VIRTUAL;
        return List.of(renamed(m), body(m, 2,
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 1, 1, 0, 0, 0, 0, hook),
                new ImmutableInstruction35c(call, 2, 0, 1, 0, 0, 0, base),
                new ImmutableInstruction10x(Opcode.RETURN_VOID)));
    }

    static List<Method> storageState(Method m) {
        if (!AccessFlags.PUBLIC.isSet(m.getAccessFlags())) fail(m.getName() + " is not public");
        ImmutableMethodReference hook = new ImmutableMethodReference(POPCAN_STORAGE, "stateChanged", List.of(m.getDefiningClass(), VOLUME), "V");
        return List.of(renamed(m), body(m, 2,
                new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, 0, 1, 0, 0, 0, hook),
                new ImmutableInstruction10x(Opcode.RETURN_VOID)));
    }

    static List<Method> endStorageSession(Method m) {
        ImmutableMethodReference hook = new ImmutableMethodReference(POPCAN_STORAGE, "endSession",
                List.of(STORAGE_CONNECTION, "Ljava/lang/String;"), "V");
        MethodImplementation was = m.getImplementation();
        List<Instruction> code = new ArrayList<>();
        int swapped = 0;
        boolean after = false;
        for (Instruction i : was.getInstructions()) {
            if (after && i.getOpcode().name().startsWith("MOVE_RESULT")) fail("the removed storage session is used");
            after = i.getOpcode() == Opcode.INVOKE_VIRTUAL && i instanceof Instruction35c c && c.getReference() instanceof MethodReference r
                    && r.getDefiningClass().equals(STORAGE_CONNECTION) && r.getName().equals("removeSession");
            if (!after) {
                code.add(i);
                continue;
            }
            Instruction35c c = (Instruction35c) i;
            code.add(new ImmutableInstruction35c(Opcode.INVOKE_STATIC, 2, c.getRegisterC(), c.getRegisterD(), 0, 0, 0, hook));
            swapped++;
        }
        if (swapped != 1) fail("StorageSessionController.onVolumeRemove removes " + swapped + " sessions");
        return List.of(new ImmutableMethod(m.getDefiningClass(), m.getName(), m.getParameters(), m.getReturnType(), m.getAccessFlags(),
                m.getAnnotations(), m.getHiddenApiRestrictions(),
                new ImmutableMethodImplementation(was.getRegisterCount(), code, was.getTryBlocks(), was.getDebugItems())));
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
