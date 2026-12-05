package app.popcan.device;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.regex.Pattern;

final class Splits {
    static final class Apk {
        final String split;
        final String configFor;
        final List<String> types;
        final List<String> required;

        Apk(String split, String configFor, List<String> types, List<String> required) {
            this.split = split == null || split.isEmpty() ? null : split;
            this.configFor = configFor == null ? "" : configFor;
            this.types = types == null ? List.of() : types;
            this.required = required == null ? List.of() : required;
        }
    }

    static final class Device {
        final List<String> abis;
        final int dpi;
        final Set<String> languages = new LinkedHashSet<>();

        Device(List<String> abis, int dpi, List<String> languages) {
            this.abis = abis;
            this.dpi = dpi;
            for (String l : languages) this.languages.add(language(l));
            this.languages.add("en");
        }
    }

    static final class Choice {
        final List<Integer> chosen = new ArrayList<>();
        final Map<Integer, String> skipped = new LinkedHashMap<>();
        String error;
    }

    private static final List<String> ABIS = List.of("armeabi", "armeabi_v7a", "arm64_v8a", "x86", "x86_64", "mips", "mips64", "riscv64");
    private static final List<String> DENSITIES = List.of("ldpi", "mdpi", "tvdpi", "hdpi", "xhdpi", "xxhdpi", "xxxhdpi");
    private static final int[] DPI = {120, 160, 213, 240, 320, 480, 640};
    private static final Set<String> TEXTURES = Set.of("astc", "atc", "dxt1", "etc1", "etc2", "latc", "paletted", "pvrtc", "s3tc", "3dc");
    private static final Pattern LANGUAGE = Pattern.compile("[a-z]{2,3}([_-][A-Za-z0-9]{2,8})*");

    private Splits() {}

    static boolean isConfig(Apk a) {
        return a.split != null && (a.split.startsWith("config.") || a.split.contains(".config."));
    }

    static String module(Apk a) {
        if (!isConfig(a)) return a.split == null ? "" : a.split;
        if (!a.configFor.isEmpty()) return a.configFor;
        int i = a.split.indexOf(".config.");
        return i < 0 ? "" : a.split.substring(0, i);
    }

    static String qualifier(Apk a) {
        int i = a.split.lastIndexOf("config.");
        return a.split.substring(i + "config.".length());
    }

    static String kind(String q) {
        if (ABIS.contains(q)) return "abi";
        if (DENSITIES.contains(q)) return "density";
        if (!TEXTURES.contains(q) && LANGUAGE.matcher(q).matches()) return "language";
        return "other";
    }

    static String abi(String q) {
        switch (q) {
            case "armeabi_v7a":
                return "armeabi-v7a";
            case "arm64_v8a":
                return "arm64-v8a";
            default:
                return q;
        }
    }

    static String language(String tag) {
        String l = tag.toLowerCase(Locale.ROOT);
        int cut = l.indexOf('_');
        if (cut < 0) cut = l.indexOf('-');
        if (cut >= 0) l = l.substring(0, cut);
        switch (l) {
            case "iw":
                return "he";
            case "in":
                return "id";
            case "ji":
                return "yi";
            default:
                return l;
        }
    }

    static Choice choose(List<Apk> apks, Device d, boolean all) {
        Choice c = new Choice();
        if (all) {
            for (int i = 0; i < apks.size(); i++) c.chosen.add(i);
            return c;
        }
        Map<String, List<Integer>> configs = new LinkedHashMap<>();
        boolean[] keep = new boolean[apks.size()];
        for (int i = 0; i < apks.size(); i++) {
            Apk a = apks.get(i);
            if (isConfig(a)) configs.computeIfAbsent(module(a), k -> new ArrayList<>()).add(i);
            else keep[i] = true;
        }
        for (Map.Entry<String, List<Integer>> m : configs.entrySet()) {
            List<Integer> abi = new ArrayList<>(), density = new ArrayList<>();
            for (int i : m.getValue()) {
                String q = qualifier(apks.get(i));
                switch (kind(q)) {
                    case "abi":
                        abi.add(i);
                        break;
                    case "density":
                        density.add(i);
                        break;
                    case "language":
                        if (d.languages.contains(language(q))) keep[i] = true;
                        else c.skipped.put(i, "language");
                        break;
                    default:
                        keep[i] = true;
                }
            }
            if (!abi.isEmpty()) {
                Integer best = null;
                for (String want : d.abis) {
                    for (int i : abi) {
                        if (abi(qualifier(apks.get(i))).equals(want)) {
                            best = i;
                            break;
                        }
                    }
                    if (best != null) break;
                }
                if (best == null && c.error == null) {
                    c.error = "no native code for " + String.join(", ", d.abis) + (m.getKey().isEmpty() ? "" : " in " + m.getKey());
                }
                for (int i : abi) {
                    if (best != null && i == best) keep[i] = true;
                    else c.skipped.put(i, "abi");
                }
            }
            if (!density.isEmpty()) {
                int best = -1, bestDpi = 0;
                for (int i : density) {
                    int dpi = DPI[DENSITIES.indexOf(qualifier(apks.get(i)))];
                    boolean better;
                    if (best < 0) better = true;
                    else if (bestDpi >= d.dpi) better = dpi >= d.dpi && dpi < bestDpi;
                    else better = dpi > bestDpi;
                    if (better) {
                        best = i;
                        bestDpi = dpi;
                    }
                }
                for (int i : density) {
                    if (i == best) keep[i] = true;
                    else c.skipped.put(i, "density");
                }
            }
        }
        requiredTypes(apks, keep, c);
        for (int i = 0; i < apks.size(); i++) {
            if (keep[i]) c.chosen.add(i);
        }
        return c;
    }

    private static void requiredTypes(List<Apk> apks, boolean[] keep, Choice c) {
        for (boolean changed = true; changed;) {
            changed = false;
            Set<String> provided = new LinkedHashSet<>(), needed = new LinkedHashSet<>();
            for (int i = 0; i < apks.size(); i++) {
                if (!keep[i]) continue;
                provided.addAll(apks.get(i).types);
                needed.addAll(apks.get(i).required);
            }
            needed.removeAll(provided);
            for (String t : needed) {
                for (int i = 0; i < apks.size(); i++) {
                    if (!keep[i] && apks.get(i).types.contains(t)) {
                        keep[i] = true;
                        c.skipped.remove(i);
                        changed = true;
                    }
                }
            }
        }
    }

    static List<String> list(String commaSeparated) {
        if (commaSeparated == null || commaSeparated.isEmpty()) return List.of();
        List<String> out = new ArrayList<>();
        for (String s : Arrays.asList(commaSeparated.split(","))) {
            if (!s.trim().isEmpty()) out.add(s.trim());
        }
        return out;
    }
}
