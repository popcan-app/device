package app.popcan.device;

import android.content.Context;
import android.content.pm.ApplicationInfo;
import android.content.pm.PackageInfo;
import android.content.pm.PackageManager;
import android.content.pm.Signature;
import android.content.pm.SigningInfo;
import android.content.res.AssetManager;
import android.content.res.Resources;
import android.content.res.XmlResourceParser;
import android.os.Build;
import android.os.LocaleList;
import java.io.ByteArrayOutputStream;
import java.io.Closeable;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Enumeration;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeSet;
import java.util.UUID;
import java.util.regex.Pattern;
import java.util.zip.ZipEntry;
import java.util.zip.ZipException;
import java.util.zip.ZipFile;
import org.json.JSONArray;
import org.json.JSONObject;
import org.xmlpull.v1.XmlPullParser;

final class Bundles {
    static final int MAX_ENTRIES = 20000;
    static final int MAX_APKS = 256;
    static final int MAX_OBB = 64;
    private static final int MAX_JSON = 1 << 20;
    private static final int MAX_XML_EVENTS = 200000;
    private static final int MAX_LABEL = 256;
    private static final Pattern OBB_NAME = Pattern.compile("[A-Za-z0-9._+-]{1,128}");
    private static final String MANIFEST = "AndroidManifest.xml";

    static final class Fail extends Exception {
        final String code;

        Fail(String code, String message) {
            super(message);
            this.code = code;
        }
    }

    static final class Part {
        final String name;
        final File file;
        final ZipFile zip;
        final ZipEntry entry;
        long size;
        String pkg;
        String split;
        String configFor;
        boolean feature;
        long versionCode;
        int minSdk;
        List<String> types = List.of();
        List<String> required = List.of();
        final Set<String> abis = new TreeSet<>();

        Part(String name, File file, ZipFile zip, ZipEntry entry) {
            this.name = name;
            this.file = file;
            this.zip = zip;
            this.entry = entry;
            this.size = file != null ? file.length() : entry.getSize();
        }

        InputStream open() throws IOException {
            return file != null ? new FileInputStream(file) : zip.getInputStream(entry);
        }
    }

    static final class Obb {
        final String name;
        final File file;
        final ZipFile zip;
        final ZipEntry entry;

        Obb(String name, ZipFile zip, ZipEntry entry) {
            this.name = name;
            this.file = null;
            this.zip = zip;
            this.entry = entry;
        }

        Obb(String name, File file) {
            this.name = name;
            this.file = file;
            this.zip = null;
            this.entry = null;
        }

        long size() {
            return file != null ? file.length() : Math.max(0, entry.getSize());
        }

        InputStream open() throws IOException {
            return file != null ? new FileInputStream(file) : zip.getInputStream(entry);
        }
    }

    static final class Plan implements Closeable {
        String format;
        Part base;
        PackageInfo info;
        String label;
        final List<Part> parts = new ArrayList<>();
        final List<Part> chosen = new ArrayList<>();
        final Map<Part, String> skipped = new LinkedHashMap<>();
        final List<Obb> obb = new ArrayList<>();
        final List<String[]> problems = new ArrayList<>();
        final Set<String> abis = new TreeSet<>();
        final List<ZipFile> zips = new ArrayList<>();

        long bytes() {
            long n = 0;
            for (Part p : chosen) n += Math.max(0, p.size);
            return n;
        }

        long obbBytes() {
            long n = 0;
            for (Obb o : obb) n += o.size();
            return n;
        }

        void problem(String code, String message) {
            problems.add(new String[] {code, message});
        }

        @Override
        public void close() {
            for (ZipFile z : zips) {
                try {
                    z.close();
                } catch (IOException ignored) {
                }
            }
        }
    }

    private Bundles() {}

    static Plan inspect(Context c, List<Uploads.Upload> ups, boolean all) throws Fail, IOException {
        Plan plan = new Plan();
        File work = new File(Uploads.dir(), "work-" + UUID.randomUUID());
        try {
            for (Uploads.Upload u : ups) {
                ZipFile z = open(u);
                plan.zips.add(z);
                if (z.getEntry(MANIFEST) != null) {
                    plan.format = ups.size() > 1 ? "splits" : "apk";
                    Part p = new Part(u.name.isEmpty() ? u.id : u.name, u.file, null, null);
                    readManifest(p, u.file, z);
                    plan.parts.add(p);
                } else if (ups.size() > 1) {
                    throw new Fail("invalid", "several uploads must all be APKs of one package");
                } else {
                    archive(plan, z);
                }
            }
            if (plan.parts.isEmpty()) throw new Fail("invalid", "no APK inside");
            if (!work.mkdirs()) throw new IOException("no work directory");
            int i = 0;
            for (Part p : plan.parts) {
                if (p.file != null) continue;
                File t = new File(work, (i++) + ".apk");
                extract(p.zip, p.entry, t);
                p.size = t.length();
                try (ZipFile z = open(t, p.name)) {
                    readManifest(p, t, z);
                }
                if (p.split == null && plan.base == null) {
                    plan.base = p;
                    describe(c, plan, t);
                }
                t.delete();
            }
            for (Part p : plan.parts) {
                if (p.split != null) continue;
                if (plan.base != null && plan.base != p) throw new Fail("invalid", "more than one base APK");
                if (plan.base == null) {
                    plan.base = p;
                    describe(c, plan, p.file);
                }
            }
            if (plan.base == null) throw new Fail("invalid", "no base APK: split APKs need the base APK of their package");
            for (Part p : plan.parts) {
                if (!plan.base.pkg.equals(p.pkg)) throw new Fail("invalid", "the APKs belong to different packages");
                if (p.versionCode != plan.base.versionCode) throw new Fail("invalid", "split " + p.split + " has another versionCode than the base");
            }
            choose(plan, all);
            check(c, plan);
            return plan;
        } catch (Fail | IOException | RuntimeException e) {
            plan.close();
            throw e;
        } finally {
            Packages.delete(work);
        }
    }

    private static ZipFile open(Uploads.Upload u) throws Fail {
        return open(u.file, u.name.isEmpty() ? u.id : u.name);
    }

    private static ZipFile open(File f, String name) throws Fail {
        try {
            return new ZipFile(f);
        } catch (ZipException e) {
            String m = String.valueOf(e.getMessage());
            if (m.contains("encrypt")) throw new Fail("invalid", name + ": encrypted archive; old encrypted APKM files are not supported, download the bundle again");
            throw new Fail("invalid", name + ": not an APK or a bundle");
        } catch (IOException e) {
            throw new Fail("invalid", name + ": not an APK or a bundle");
        }
    }

    private static void archive(Plan plan, ZipFile z) throws Fail, IOException {
        boolean xapk = false, apkm = false, toc = false;
        List<ZipEntry> root = new ArrayList<>(), splits = new ArrayList<>(), standalone = new ArrayList<>();
        int n = 0;
        for (Enumeration<? extends ZipEntry> en = z.entries(); en.hasMoreElements();) {
            ZipEntry e = en.nextElement();
            if (++n > MAX_ENTRIES) throw new Fail("invalid", "more than " + MAX_ENTRIES + " entries");
            String name = e.getName();
            if (e.isDirectory()) continue;
            if (name.equals("manifest.json")) xapk = true;
            else if (name.equals("info.json")) apkm = true;
            else if (name.equals("toc.pb")) toc = true;
            if (!name.toLowerCase(java.util.Locale.ROOT).endsWith(".apk") || !safe(name)) continue;
            if (name.indexOf('/') < 0) root.add(e);
            else if (name.startsWith("splits/") || name.startsWith("asset-slices/")) splits.add(e);
            else if (name.startsWith("standalones/")) standalone.add(e);
        }
        plan.format = xapk ? "xapk" : apkm ? "apkm" : "apks";
        List<ZipEntry> apks = new ArrayList<>(root);
        apks.addAll(splits);
        if (apks.isEmpty() && !standalone.isEmpty()) throw new Fail("invalid", "only standalone APKs for old Android versions inside");
        if (apks.isEmpty()) throw new Fail("invalid", "no APK inside" + (toc ? " (toc.pb without splits)" : ""));
        if (apks.size() > MAX_APKS) throw new Fail("invalid", "more than " + MAX_APKS + " APKs inside");
        for (ZipEntry e : apks) plan.parts.add(new Part(e.getName(), null, z, e));
        obb(plan, z, xapk);
    }

    private static void obb(Plan plan, ZipFile z, boolean xapk) throws Fail, IOException {
        Map<String, Obb> found = new LinkedHashMap<>();
        if (xapk) {
            JSONObject m;
            try {
                m = new JSONObject(new String(read(z, z.getEntry("manifest.json"), MAX_JSON), StandardCharsets.UTF_8));
            } catch (org.json.JSONException e) {
                throw new Fail("invalid", "manifest.json is not a JSON object");
            }
            JSONArray ex = m.optJSONArray("expansions");
            for (int i = 0; ex != null && i < ex.length(); i++) {
                JSONObject o = ex.optJSONObject(i);
                if (o == null) continue;
                ZipEntry e = z.getEntry(o.optString("file", ""));
                if (e == null || e.isDirectory() || !safe(e.getName())) continue;
                String target = o.optString("install_path", e.getName());
                String base = target.substring(target.lastIndexOf('/') + 1);
                if (OBB_NAME.matcher(base).matches() && !base.startsWith(".")) found.put(e.getName(), new Obb(base, z, e));
            }
        }
        for (Enumeration<? extends ZipEntry> en = z.entries(); en.hasMoreElements();) {
            ZipEntry e = en.nextElement();
            String name = e.getName();
            if (e.isDirectory() || !name.startsWith("Android/obb/") || !safe(name) || found.containsKey(name)) continue;
            String[] seg = name.split("/");
            if (seg.length != 4 || !OBB_NAME.matcher(seg[3]).matches() || seg[3].startsWith(".")) continue;
            found.put(name, new Obb(seg[3], z, e));
        }
        if (found.size() > MAX_OBB) throw new Fail("invalid", "more than " + MAX_OBB + " OBB files");
        Set<String> names = new TreeSet<>();
        for (Obb o : found.values()) {
            if (!names.add(o.name)) throw new Fail("invalid", "two OBB files named " + o.name);
            plan.obb.add(o);
        }
    }

    static boolean safe(String name) {
        if (name.startsWith("/") || name.indexOf('\\') >= 0 || name.indexOf('\0') >= 0) return false;
        for (String s : name.split("/")) {
            if (s.equals("..")) return false;
        }
        return true;
    }

    private static byte[] read(ZipFile z, ZipEntry e, int max) throws IOException, Fail {
        ByteArrayOutputStream b = new ByteArrayOutputStream();
        try (InputStream in = z.getInputStream(e)) {
            byte[] buf = new byte[8192];
            for (int n; (n = in.read(buf)) > 0;) {
                b.write(buf, 0, n);
                if (b.size() > max) throw new Fail("invalid", e.getName() + " is larger than " + max + " bytes");
            }
        }
        return b.toByteArray();
    }

    private static void extract(ZipFile z, ZipEntry e, File to) throws IOException, Fail {
        long need = Math.max(0, e.getSize());
        if (Uploads.dir().getUsableSpace() < need + Uploads.RESERVE) throw new Fail("storage", "not enough free space to inspect " + e.getName());
        long total = 0;
        try (InputStream in = z.getInputStream(e); OutputStream out = new FileOutputStream(to)) {
            byte[] buf = new byte[1 << 20];
            for (int n; (n = in.read(buf)) > 0;) {
                total += n;
                if (total > Uploads.MAX_SIZE) throw new Fail("invalid", e.getName() + " expands beyond " + Uploads.MAX_SIZE + " bytes");
                out.write(buf, 0, n);
            }
        }
    }

    private static void readManifest(Part p, File f, ZipFile z) throws Fail {
        int n = 0;
        for (Enumeration<? extends ZipEntry> en = z.entries(); en.hasMoreElements();) {
            ZipEntry e = en.nextElement();
            if (++n > MAX_ENTRIES) throw new Fail("invalid", p.name + ": more than " + MAX_ENTRIES + " entries");
            String[] seg = e.getName().split("/");
            if (seg.length >= 3 && seg[0].equals("lib") && !seg[1].isEmpty()) p.abis.add(seg[1]);
        }
        if (z.getEntry(MANIFEST) == null) throw new Fail("invalid", p.name + ": not an APK");
        AssetManager am = null;
        try {
            am = AssetManager.class.getConstructor().newInstance();
            int cookie = (int) AssetManager.class.getMethod("addAssetPath", String.class).invoke(am, f.getPath());
            if (cookie == 0) throw new Fail("invalid", p.name + ": not an APK");
            try (XmlResourceParser x = am.openXmlResourceParser(cookie, MANIFEST)) {
                int events = 0;
                for (int t; (t = x.next()) != XmlPullParser.END_DOCUMENT;) {
                    if (++events > MAX_XML_EVENTS) throw new Fail("invalid", p.name + ": manifest too large");
                    if (t != XmlPullParser.START_TAG) continue;
                    if (x.getDepth() == 1 && "manifest".equals(x.getName())) manifest(p, x);
                    else if (x.getDepth() == 2 && "uses-sdk".equals(x.getName())) p.minSdk = minSdk(x);
                }
            }
        } catch (Fail e) {
            throw e;
        } catch (Exception e) {
            throw new Fail("invalid", p.name + ": the manifest could not be read");
        } finally {
            if (am != null) am.close();
        }
        if (p.pkg == null || p.pkg.isEmpty()) throw new Fail("invalid", p.name + ": no package name");
    }

    private static void manifest(Part p, XmlResourceParser x) {
        p.pkg = string(x, 0, "package");
        p.split = string(x, 0, "split");
        if (p.split != null && p.split.isEmpty()) p.split = null;
        p.configFor = string(x, Resources.getSystem().getIdentifier("configForSplit", "attr", "android"), "configForSplit");
        int i = index(x, android.R.attr.isFeatureSplit, "isFeatureSplit");
        p.feature = i >= 0 && x.getAttributeBooleanValue(i, false);
        i = index(x, android.R.attr.versionCode, "versionCode");
        long code = i >= 0 ? x.getAttributeIntValue(i, 0) & 0xffffffffL : 0;
        i = index(x, android.R.attr.versionCodeMajor, "versionCodeMajor");
        long major = i >= 0 ? x.getAttributeIntValue(i, 0) : 0;
        p.versionCode = (major << 32) | code;
        p.types = Splits.list(string(x, android.R.attr.splitTypes, "splitTypes"));
        p.required = Splits.list(string(x, android.R.attr.requiredSplitTypes, "requiredSplitTypes"));
    }

    private static int minSdk(XmlResourceParser x) {
        int i = index(x, android.R.attr.minSdkVersion, "minSdkVersion");
        if (i < 0) return 1;
        int v = x.getAttributeIntValue(i, -1);
        if (v >= 0) return v;
        try {
            return Integer.parseInt(String.valueOf(x.getAttributeValue(i)).trim());
        } catch (NumberFormatException e) {
            return 10000;
        }
    }

    private static int index(XmlResourceParser x, int res, String name) {
        for (int i = 0; i < x.getAttributeCount(); i++) {
            int r = x.getAttributeNameResource(i);
            if (r != 0 ? r == res : name.equals(x.getAttributeName(i))) return i;
        }
        return -1;
    }

    private static String string(XmlResourceParser x, int res, String name) {
        int i = index(x, res, name);
        return i < 0 ? null : x.getAttributeValue(i);
    }

    private static void describe(Context c, Plan plan, File f) {
        PackageManager pm = c.getPackageManager();
        PackageInfo pi = pm.getPackageArchiveInfo(f.getPath(),
                PackageManager.PackageInfoFlags.of(PackageManager.GET_PERMISSIONS | PackageManager.GET_SIGNING_CERTIFICATES));
        plan.info = pi;
        if (pi == null || pi.applicationInfo == null) return;
        ApplicationInfo ai = pi.applicationInfo;
        ai.sourceDir = f.getPath();
        ai.publicSourceDir = f.getPath();
        try {
            String l = String.valueOf(ai.loadLabel(pm));
            plan.label = l.length() > MAX_LABEL ? l.substring(0, MAX_LABEL) : l;
        } catch (RuntimeException ignored) {
        }
    }

    static Splits.Device device() {
        List<String> langs = new ArrayList<>();
        LocaleList ll = Resources.getSystem().getConfiguration().getLocales();
        for (int i = 0; i < ll.size(); i++) langs.add(ll.get(i).getLanguage());
        return new Splits.Device(Arrays.asList(Build.SUPPORTED_ABIS), Resources.getSystem().getDisplayMetrics().densityDpi, langs);
    }

    private static void choose(Plan plan, boolean all) {
        List<Part> ordered = new ArrayList<>();
        ordered.add(plan.base);
        for (Part p : plan.parts) {
            if (p != plan.base) ordered.add(p);
        }
        List<Splits.Apk> apks = new ArrayList<>();
        for (Part p : ordered) apks.add(new Splits.Apk(p.split, p.configFor, p.types, p.required));
        Splits.Choice ch = Splits.choose(apks, device(), all);
        if (ch.error != null) plan.problem("incompatible", ch.error);
        for (int i : ch.chosen) plan.chosen.add(ordered.get(i));
        for (Map.Entry<Integer, String> e : ch.skipped.entrySet()) plan.skipped.put(ordered.get(e.getKey()), e.getValue());
        for (Part p : plan.chosen) plan.abis.addAll(p.abis);
    }

    private static void check(Context c, Plan plan) throws IOException {
        if (plan.base.minSdk > Build.VERSION.SDK_INT) {
            plan.problem("incompatible", "needs Android API " + plan.base.minSdk + ", the device has " + Build.VERSION.SDK_INT);
            return;
        }
        if (plan.info == null || plan.info.applicationInfo == null) {
            plan.problem("invalid", "the base APK could not be parsed");
            return;
        }
        int min = plan.info.applicationInfo.minSdkVersion;
        if (min > Build.VERSION.SDK_INT) plan.problem("incompatible", "needs Android API " + min + ", the device has " + Build.VERSION.SDK_INT);
        if (!plan.abis.isEmpty()) {
            boolean any = false;
            for (String a : Build.SUPPORTED_ABIS) any |= plan.abis.contains(a);
            if (!any) plan.problem("incompatible", "native code only for " + String.join(", ", plan.abis) + "; the device runs " + String.join(", ", Build.SUPPORTED_ABIS));
        }
        if (plan.info.signingInfo == null) plan.problem("signature", "the base APK is not signed or its signature does not verify");
        String platform = PlatformApps.refusal(plan.info.sharedUserId, certificates(plan.info.signingInfo), certificates(platform(c)));
        if (platform != null) plan.problem("blocked", platform);
    }

    private static SigningInfo platform(Context c) throws IOException {
        try {
            return c.getPackageManager().getPackageInfo("android", PackageManager.PackageInfoFlags.of(PackageManager.GET_SIGNING_CERTIFICATES)).signingInfo;
        } catch (PackageManager.NameNotFoundException e) {
            throw new IOException("the platform's certificate is unknown");
        }
    }

    private static Set<String> certificates(SigningInfo s) {
        Set<String> out = new HashSet<>();
        if (s == null) return out;
        for (Signature[] list : new Signature[][] {s.getApkContentsSigners(), s.getSigningCertificateHistory()}) {
            if (list != null) for (Signature c : list) out.add(c.toCharsString());
        }
        return out;
    }
}
