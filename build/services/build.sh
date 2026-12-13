#!/bin/sh
# Builds /out/services.jar: the image's services.jar with
# ComputerEngine.generatePackageInfo wrapped by SignatureOverride.apply,
# WindowState.getTouchOcclusionMode answering ALLOW, Dimmer$DimState.makeDimLayer
# wrapped by PopcanTouches.trusted, and both helpers as one more dex. Every other
# entry is unchanged.
set -eu
BT=/w/build-tools
JAR=/w/platform/android.jar
W=/w/services
LIBS="$W/lib/smali-dexlib2.jar:$W/lib/guava.jar"
cd "$W"
rm -rf stubs-classes helper-classes helper-dex patch-classes
mkdir -p stubs-classes helper-classes helper-dex patch-classes /out
javac -nowarn --release 11 -encoding UTF-8 -cp "$JAR" -d stubs-classes $(find stubs -name '*.java')
javac -nowarn --release 11 -encoding UTF-8 -cp "stubs-classes:$JAR" -d helper-classes \
  src/com/android/server/pm/SignatureOverride.java src/com/android/server/wm/PopcanTouches.java
java -cp "$BT/lib/d8.jar" com.android.tools.r8.D8 --release --min-api 28 --lib "$JAR" --classpath stubs-classes \
  --output helper-dex helper-classes/com/android/server/pm/SignatureOverride.class helper-classes/com/android/server/wm/PopcanTouches.class
javac --release 21 -encoding UTF-8 -cp "$LIBS" -d patch-classes Patch.java
java -cp "patch-classes:$LIBS" Patch /in/services.jar helper-dex/classes.dex unaligned.jar
"$BT/zipalign" -f 4 unaligned.jar /out/services.jar
"$BT/zipalign" -c 4 /out/services.jar
rm -f unaligned.jar

mkdir -p check && cd check
unzip -q /in/services.jar -d stock
unzip -q /out/services.jar -d patched
[ "$(cd stock && find . -type f | sort | xargs sha256sum | grep -v '\.dex$' | sha256sum)" = \
  "$(cd patched && find . -type f | sort | xargs sha256sum | grep -v '\.dex$' | sha256sum)" ]
n=$(ls stock/classes*.dex | wc -l)
[ "$(ls patched/classes*.dex | wc -l)" -eq $((n + 1)) ]
for d in patched/classes*.dex; do
  "$BT/dexdump" "$d" >/dev/null
  if [ -f "stock/$(basename "$d")" ] && ! cmp -s "$d" "stock/$(basename "$d")"; then "$BT/dexdump" -d "$d"; fi
done > dump.txt
one() { [ "$(grep -cF -- "$1" dump.txt)" = 1 ]; }
one 'invoke-virtual/range {v1, v2, v3, v4, v5}, Lcom/android/server/pm/ComputerEngine;.generatePackageInfoBase:(Lcom/android/server/pm/pkg/PackageStateInternal;JI)Landroid/content/pm/PackageInfo;'
one 'invoke-static {v0, v2, v5}, Lcom/android/server/pm/SignatureOverride;.apply:(Landroid/content/pm/PackageInfo;Lcom/android/server/pm/pkg/PackageState;I)Landroid/content/pm/PackageInfo;'
one 'invoke-virtual {v1}, Lcom/android/server/wm/Dimmer$DimState;.makeDimLayerBase:()Landroid/view/SurfaceControl;'
one 'invoke-static {v0}, Lcom/android/server/wm/PopcanTouches;.trusted:(Landroid/view/SurfaceControl;)Landroid/view/SurfaceControl;'
grep -A 12 "name          : 'getTouchOcclusionMode'" dump.txt | grep -q '|0000: const/4 v0, #int 2'
grep -q "com.android.server.pm.ComputerEngine.generatePackageInfoBase:(Lcom/android/server/pm/pkg/PackageStateInternal;JI)Landroid/content/pm/PackageInfo;" dump.txt
grep -q 'com.android.server.wm.Dimmer$DimState.makeDimLayerBase:()Landroid/view/SurfaceControl;' dump.txt
helpers="patched/classes$((n + 1)).dex"
"$BT/dexdump" "$helpers" | grep -q "Class descriptor  : 'Lcom/android/server/pm/SignatureOverride;'"
"$BT/dexdump" "$helpers" | grep -q "Class descriptor  : 'Lcom/android/server/wm/PopcanTouches;'"
cd .. && rm -rf check
chmod 755 /out && chmod 644 /out/services.jar
