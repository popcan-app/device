#!/bin/sh
# Builds test packages for the installer into /out, never shipped: one app
# with density, language and ABI splits packed as APK set, APKS, XAPK (with an
# OBB file) and APKM, an upgrade, a build signed with another key, two
# packages sharing a uid, two versions of a package asking for permissions (the second for one
# more), one with the package name of an app on Google Play, and packages the device must refuse (32-bit ARM only, minSdk 37, signed with the platform's key, joining its user).
set -eu
BT=/w/build-tools
JAR=/w/platform/android.jar
PKG=app.popcan.fixture
W=/w/fixtures
mkdir -p "$W" /out
cd "$W"
for k in a b; do
  keytool -genkeypair -keystore $k.jks -storepass popcan -keypass popcan -alias app -dname CN=popcan-fixture-$k \
    -keyalg RSA -keysize 2048 -validity 36500 >/dev/null 2>&1
done
sign() { java -jar "$BT/lib/apksigner.jar" sign --v4-signing-enabled false --ks "$1.jks" --ks-pass pass:popcan --out "$3" "$2"; }
png() { python3 -c 'import sys,zlib,struct
def c(t,d): return struct.pack(">I",len(d))+t+d+struct.pack(">I",zlib.crc32(t+d))
sys.stdout.buffer.write(b"\x89PNG\r\n\x1a\n"+c(b"IHDR",struct.pack(">IIBBBBB",1,1,8,2,0,0,0))+c(b"IDAT",zlib.compress(b"\0\0\0\0"))+c(b"IEND",b""))' > "$1"; }
manifest() {
  printf '<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="%s"%s android:versionCode="%s" android:versionName="%s">\n  <uses-sdk android:minSdkVersion="%s" android:targetSdkVersion="36" />\n  <application android:label="@string/name" android:hasCode="false" />\n</manifest>\n' "$1" "$2" "$3" "$3.0" "$4"
}
split_manifest() {
  printf '<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="%s" split="%s" android:versionCode="%s">\n  <application android:hasCode="false" />\n</manifest>\n' "$1" "$2" "$3"
}
app() {
  pkg=$1 version=$2 min=$3 key=$4 out=$5
  rm -rf src gen && mkdir -p src/res/values src/res/values-ru src/res/values-de src/res/drawable-mdpi src/res/drawable-xxhdpi gen
  echo '<resources><string name="name">Fixture</string></resources>' > src/res/values/strings.xml
  echo '<resources><string name="name">Фикстура</string></resources>' > src/res/values-ru/strings.xml
  echo '<resources><string name="name">Testpaket</string></resources>' > src/res/values-de/strings.xml
  png src/res/drawable-mdpi/dot.png; png src/res/drawable-xxhdpi/dot.png
  manifest "$pkg" "" "$version" "$min" > src/AndroidManifest.xml
  aapt2 compile --dir src/res -o res.zip
  mkdir -p "$out"
  aapt2 link -o gen/base.apk -I "$JAR" --manifest src/AndroidManifest.xml res.zip \
    --split gen/mdpi.apk:mdpi --split gen/xxhdpi.apk:xxhdpi --split gen/ru.apk:ru --split gen/de.apk:de
  for abi in arm64-v8a armeabi-v7a x86_64; do
    name=config.$(echo $abi | tr - _)
    split_manifest "$pkg" "$name" "$version" > gen/m.xml
    aapt2 link -o "gen/$abi.apk" -I "$JAR" --manifest gen/m.xml
    mkdir -p "gen/lib/$abi" && printf '\177ELF fixture' > "gen/lib/$abi/libfixture.so"
    (cd gen && zip -q -0 "$abi.apk" "lib/$abi/libfixture.so")
  done
  for f in base mdpi xxhdpi ru de arm64-v8a armeabi-v7a x86_64; do
    "$BT/zipalign" -f -P 16 4 "gen/$f.apk" "gen/$f.aligned.apk"
    split=$(aapt2 dump badging "gen/$f.aligned.apk" 2>/dev/null | sed -n "s/.*split='\([^']*\)'.*/\1/p" | head -1)
    sign "$key" "gen/$f.aligned.apk" "$out/${split:-base}.apk"
  done
  rm -rf src gen res.zip
}
app $PKG 2 30 a v2
app $PKG 3 30 b other
app $PKG 1 30 a v1
cp v1/base.apk /out/fixture.apk
cp v2/base.apk /out/fixture-v2.apk
cp other/base.apk /out/fixture-other-key.apk
cp v1/config.arm64_v8a.apk /out/fixture-split-only.apk
(mkdir -p apks/splits && cd apks && cp ../v1/base.apk splits/base-master.apk \
  && for f in ../v1/config.*.apk; do n=$(basename "$f" .apk); cp "$f" "splits/base-${n#config.}.apk"; done \
  && : > toc.pb && zip -q -r /out/fixture.apks toc.pb splits)
mkdir -p xapk/Android/obb/$PKG && cd xapk && cp ../v1/*.apk . && mv base.apk $PKG.apk \
  && head -c 1048576 /dev/zero | tr '\0' 'o' > Android/obb/$PKG/main.1.$PKG.obb \
  && printf '{"xapk_version":2,"package_name":"%s","version_code":"1","split_apks":[{"file":"%s.apk","id":"base"}],"expansions":[{"file":"Android/obb/%s/main.1.%s.obb","install_location":"EXTERNAL_STORAGE","install_path":"Android/obb/%s/main.1.%s.obb"}]}' \
     $PKG $PKG $PKG $PKG $PKG $PKG > manifest.json \
  && zip -q -r /out/fixture.xapk manifest.json ./*.apk Android && cd ..
(mkdir -p apkm && cd apkm && cp ../v1/base.apk . && for f in ../v1/config.*.apk; do cp "$f" "split_$(basename "$f")"; done \
  && printf '{"pname":"%s","versioncode":"1"}' $PKG > info.json && zip -q /out/fixture.apkm info.json ./*.apk)
rm -rf src gen && mkdir -p src/res/values gen/lib/armeabi-v7a
echo '<resources><string name="name">Fixture</string></resources>' > src/res/values/strings.xml
aapt2 compile --dir src/res -o res.zip
manifest $PKG.v7a "" 1 30 > src/AndroidManifest.xml
aapt2 link -o gen/v7a.apk -I "$JAR" --manifest src/AndroidManifest.xml res.zip
printf '\177ELF fixture' > gen/lib/armeabi-v7a/libfixture.so
(cd gen && zip -q -0 v7a.apk lib/armeabi-v7a/libfixture.so)
manifest $PKG.future "" 1 37 > src/AndroidManifest.xml
aapt2 link -o gen/future.apk -I "$JAR" --manifest src/AndroidManifest.xml res.zip
for n in a b; do
  manifest $PKG.shared$n ' android:sharedUserId="app.popcan.fixture.shared"' 1 30 > src/AndroidManifest.xml
  aapt2 link -o gen/shared-$n.apk -I "$JAR" --manifest src/AndroidManifest.xml res.zip
done
manifest $PKG.platform "" 1 30 > src/AndroidManifest.xml
aapt2 link -o gen/platform-key.apk -I "$JAR" --manifest src/AndroidManifest.xml res.zip
manifest $PKG.platform ' android:sharedUserId="android.uid.system"' 1 30 > src/AndroidManifest.xml
aapt2 link -o gen/platform-uid.apk -I "$JAR" --manifest src/AndroidManifest.xml res.zip
manifest com.beemdevelopment.aegis "" 1 30 > src/AndroidManifest.xml
aapt2 link -o gen/play-name.apk -I "$JAR" --manifest src/AndroidManifest.xml res.zip
for v in 1 2; do
  uses="CAMERA READ_CONTACTS SCHEDULE_EXACT_ALARM WRITE_SECURE_SETTINGS"
  [ $v = 1 ] || uses="$uses RECORD_AUDIO"
  { printf '<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="%s.perms" android:versionCode="%s" android:versionName="%s.0">\n' $PKG $v $v
    printf '  <uses-sdk android:minSdkVersion="30" android:targetSdkVersion="36" />\n'
    for u in $uses; do printf '  <uses-permission android:name="android.permission.%s" />\n' "$u"; done
    printf '  <application android:label="@string/name" android:hasCode="false" />\n</manifest>\n'; } > src/AndroidManifest.xml
  aapt2 link -o gen/perms-v$v.apk -I "$JAR" --manifest src/AndroidManifest.xml res.zip
done
for f in v7a future platform-uid shared-a shared-b play-name perms-v1 perms-v2; do "$BT/zipalign" -f -P 16 4 "gen/$f.apk" "gen/$f.a.apk"; sign a "gen/$f.a.apk" "/out/fixture-$f.apk"; done
"$BT/zipalign" -f -P 16 4 gen/platform-key.apk gen/platform-key.a.apk
java -jar "$BT/lib/apksigner.jar" sign --v4-signing-enabled false --key /key/platform.pk8 --cert /key/platform.x509.pem --out /out/fixture-platform-key.apk gen/platform-key.a.apk
rm -rf "$W"
ls -l /out
