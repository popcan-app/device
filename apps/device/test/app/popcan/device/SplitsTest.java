package app.popcan.device;

import java.util.ArrayList;
import java.util.List;

public final class SplitsTest {
    private static int failures;

    public static void main(String[] args) {
        Splits.Device phone = new Splits.Device(List.of("arm64-v8a", "armeabi-v7a", "armeabi"), 420, List.of("ru-RU", "de"));
        Splits.Device x86 = new Splits.Device(List.of("x86_64"), 160, List.of("iw-IL"));
        List<Splits.Apk> bundle = List.of(
                apk(null), apk("config.arm64_v8a"), apk("config.armeabi_v7a"), apk("config.x86_64"),
                apk("config.mdpi"), apk("config.xhdpi"), apk("config.xxhdpi"), apk("config.xxxhdpi"),
                apk("config.en"), apk("config.ru"), apk("config.fr"), apk("config.he"), apk("config.astc"),
                apk("camera"), apk("camera.config.arm64_v8a"), apk("camera.config.x86_64"), apk("camera.config.de"));

        Splits.Choice c = Splits.choose(bundle, phone, false);
        check("phone chosen", names(bundle, c.chosen), "base config.arm64_v8a config.xxhdpi config.en config.ru config.astc camera camera.config.arm64_v8a camera.config.de");
        check("phone error", String.valueOf(c.error), "null");
        check("phone skipped reason", c.skipped.get(2), "abi");
        check("phone skipped density", c.skipped.get(4), "density");
        check("phone skipped language", c.skipped.get(10), "language");

        c = Splits.choose(bundle, x86, false);
        check("x86 chosen", names(bundle, c.chosen), "base config.x86_64 config.mdpi config.en config.he config.astc camera camera.config.x86_64");

        c = Splits.choose(bundle, new Splits.Device(List.of("arm64-v8a"), 800, List.of("en-US")), false);
        check("high dpi takes the largest", names(bundle, c.chosen).contains("config.xxxhdpi") + "", "true");

        c = Splits.choose(List.of(apk(null), apk("config.x86_64")), phone, false);
        check("no matching abi", String.valueOf(c.error != null), "true");

        c = Splits.choose(bundle, phone, true);
        check("all", c.chosen.size() + "", bundle.size() + "");

        List<Splits.Apk> typed = List.of(
                new Splits.Apk(null, null, List.of(), List.of("base__lang")),
                new Splits.Apk("config.fr", null, List.of("base__lang"), List.of()),
                new Splits.Apk("config.ja", null, List.of("base__lang"), List.of()));
        c = Splits.choose(typed, phone, false);
        check("required split types", names(typed, c.chosen), "base config.fr config.ja");

        c = Splits.choose(List.of(apk(null), new Splits.Apk("config.arm64_v8a", "feature", null, null)), phone, false);
        check("configFor", Splits.module(new Splits.Apk("config.arm64_v8a", "feature", null, null)), "feature");

        check("kind abi", Splits.kind("arm64_v8a"), "abi");
        check("abi x86_64", Splits.abi("x86_64"), "x86_64");
        check("abi v7a", Splits.abi("armeabi_v7a"), "armeabi-v7a");
        check("kind texture", Splits.kind("atc"), "other");
        check("kind region", Splits.kind("pt_BR"), "language");
        check("language", Splits.language("in_ID"), "id");

        if (failures > 0) {
            System.err.println(failures + " failures");
            System.exit(1);
        }
        System.out.println("SplitsTest ok");
    }

    private static Splits.Apk apk(String split) {
        return new Splits.Apk(split, null, null, null);
    }

    private static String names(List<Splits.Apk> apks, List<Integer> idx) {
        List<String> out = new ArrayList<>();
        for (int i : idx) out.add(apks.get(i).split == null ? "base" : apks.get(i).split);
        return String.join(" ", out);
    }

    private static void check(String name, String got, String want) {
        if (!want.equals(got)) {
            failures++;
            System.err.println(name + ": got [" + got + "], want [" + want + "]");
        }
    }
}
