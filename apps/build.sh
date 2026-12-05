#!/bin/sh
# Builds the app in $1 (res/ plus a vendored res-translations/ when present)
# into /out/$2.apk with aapt2, javac (against
# android.jar plus the app's compile-only stubs of hidden APIs), d8 and
# apksigner. With KEY and CERT set it signs with that key, otherwise with
# one made for this build and thrown away.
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
aapt2 link -o unsigned.apk -I "$JAR" --manifest AndroidManifest.xml --java gen --min-sdk-version 36 --target-sdk-version 36 "$@"
[ -z "$(find stubs -name '*.java')" ] || javac -nowarn --release 11 -encoding UTF-8 -cp "$JAR" -d stubs-classes $(find stubs -name '*.java')
javac --release 11 -encoding UTF-8 -cp "stubs-classes:$JAR" -d classes $(find src gen -name '*.java')
java -cp "$BT/lib/d8.jar" com.android.tools.r8.D8 --release --min-api 34 --lib "$JAR" --classpath stubs-classes \
  --output dex $(find classes -name '*.class')
cp dex/classes.dex .
zip -q -X unsigned.apk classes.dex
"$BT/zipalign" -f -P 16 4 unsigned.apk aligned.apk
if [ -n "${KEY:-}" ]; then
  java -jar "$BT/lib/apksigner.jar" sign --key "$KEY" --cert "$CERT" --out /out/$name.apk aligned.apk
else
  keytool -genkeypair -keystore k.jks -storepass popcan -keypass popcan -alias app -dname CN=popcan-$name \
    -keyalg RSA -keysize 3072 -validity 36500 >/dev/null 2>&1
  java -jar "$BT/lib/apksigner.jar" sign --ks k.jks --ks-pass pass:popcan --out /out/$name.apk aligned.apk
fi
rm -f k.jks unsigned.apk aligned.apk res.zip res-translations.zip classes.dex
java -jar "$BT/lib/apksigner.jar" verify /out/$name.apk
chmod 644 /out/$name.apk
