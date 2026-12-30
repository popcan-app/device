#!/bin/sh
# Builds the app in $1 (res/ plus a vendored res-translations/ when present)
# into /out/$2.apk with aapt2, javac (against
# android.jar plus the app's compile-only stubs of hidden APIs), d8 and
# apksigner. Each native/<x>.c becomes the program lib<x>.so for TARGETARCH. With KEY and CERT set it signs with that key, otherwise with
# one made for this build and thrown away. RENAME gives the app another package name.
set -eu
BT=/w/build-tools
JAR=/w/platform/android.jar
src=$1 name=$2
cd "$src"
mkdir -p stubs
rm -rf gen classes stubs-classes dex
mkdir -p gen classes stubs-classes dex /out
aapt2 compile --dir res -o res.zip
set -- res.zip
if [ -d res-translations ]; then
  aapt2 compile --dir res-translations -o res-translations.zip
  set -- "$@" res-translations.zip
fi
aapt2 link -o unsigned.apk -I "$JAR" --manifest AndroidManifest.xml --java gen --min-sdk-version 36 --target-sdk-version 36 ${RENAME:+--rename-manifest-package "$RENAME"} "$@"
[ -z "$(find stubs -name '*.java')" ] || javac -nowarn --release 11 -encoding UTF-8 -cp "$JAR" -d stubs-classes $(find stubs -name '*.java')
libs=$(find libs -name '*.jar' 2>/dev/null || true)
javac --release 11 -encoding UTF-8 -cp "stubs-classes:$JAR$(printf ':%s' $libs)" -d classes $(find src gen -name '*.java')
java -cp "$BT/lib/d8.jar" com.android.tools.r8.D8 --release --min-api 34 --lib "$JAR" --classpath stubs-classes \
  --output dex $(find classes -name '*.class') $libs
cp dex/classes.dex .
zip -q -X unsigned.apk classes.dex
if [ -d native ]; then
  case "${TARGETARCH:?}" in
    amd64) abi=x86_64 triple=x86_64-linux-android ;;
    arm64) abi=arm64-v8a triple=aarch64-linux-android ;;
    *) echo "unsupported TARGETARCH: $TARGETARCH" >&2; exit 1 ;;
  esac
  mkdir -p "lib/$abi"
  for f in native/*.c; do
    "/w/ndk/toolchains/llvm/prebuilt/linux-x86_64/bin/${triple}33-clang" -std=gnu11 -O2 -Wall -Wextra -Werror \
      -o "lib/$abi/lib$(basename "$f" .c).so" "$f"
  done
  zip -q -X -r unsigned.apk lib
fi
"$BT/zipalign" -f -P 16 4 unsigned.apk aligned.apk
if [ -n "${KEY:-}" ]; then
  java -jar "$BT/lib/apksigner.jar" sign --key "$KEY" --cert "$CERT" --out /out/$name.apk aligned.apk
else
  keytool -genkeypair -keystore k.jks -storepass popcan -keypass popcan -alias app -dname CN=popcan-$name \
    -keyalg RSA -keysize 3072 -validity 36500 >/dev/null 2>&1
  java -jar "$BT/lib/apksigner.jar" sign --ks k.jks --ks-pass pass:popcan --out /out/$name.apk aligned.apk
fi
rm -rf lib
rm -f k.jks unsigned.apk aligned.apk res.zip res-translations.zip classes.dex
java -jar "$BT/lib/apksigner.jar" verify /out/$name.apk
chmod 644 /out/$name.apk
