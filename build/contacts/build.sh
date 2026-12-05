#!/bin/sh
# Builds /out/ContactsProvider.apk: the image's ContactsProvider with the
# methods in Patch.HOOKS routed through PopcanVisibility (per-app contacts visibility) and
# PopcanVisibility as one more dex, signed again with the shared key it had.
set -eu
BT=/w/build-tools
JAR=/w/platform/android.jar
W=/w/contacts
LIBS="$W/lib/smali-dexlib2.jar:$W/lib/guava.jar"
cd "$W"
rm -rf stubs-classes helper-classes helper-dex patch-classes check
mkdir -p stubs-classes helper-classes helper-dex patch-classes /out
javac -nowarn --release 11 -encoding UTF-8 -cp "$JAR" -d stubs-classes $(find stubs -name '*.java')
javac -nowarn --release 17 -encoding UTF-8 -cp "stubs-classes:$JAR" -d helper-classes src/com/android/providers/contacts/PopcanVisibility.java
java -cp "$BT/lib/d8.jar" com.android.tools.r8.D8 --release --min-api 28 --lib "$JAR" --classpath stubs-classes \
  --output helper-dex $(find helper-classes -name '*.class')
javac --release 21 -encoding UTF-8 -cp "$LIBS" -d patch-classes Patch.java
java -cp "patch-classes:$LIBS" Patch /in/ContactsProvider.apk helper-dex/classes.dex unaligned.apk
"$BT/zipalign" -f -p 4 unaligned.apk aligned.apk
apksigner sign --key /key/shared.pk8 --cert /key/shared.x509.pem --v1-signing-enabled false --v2-signing-enabled false \
  --v3-signing-enabled true --out /out/ContactsProvider.apk aligned.apk
rm -f unaligned.apk aligned.apk /out/ContactsProvider.apk.idsig
"$BT/zipalign" -c -p 4 /out/ContactsProvider.apk
apksigner verify --print-certs /out/ContactsProvider.apk | grep -q "Signer #1 certificate SHA-256 digest: $SHARED_CERT_DIGEST"
apksigner verify --print-certs /in/ContactsProvider.apk | grep -q "Signer #1 certificate SHA-256 digest: $SHARED_CERT_DIGEST"
[ "$(aapt2 dump packagename /out/ContactsProvider.apk)" = com.android.providers.contacts ]

mkdir check && cd check
unzip -q /in/ContactsProvider.apk -d stock
unzip -q /out/ContactsProvider.apk -d patched
rm -rf stock/META-INF patched/META-INF
[ "$(cd stock && find . -type f ! -name '*.dex' | sort | xargs sha256sum | sha256sum)" = \
  "$(cd patched && find . -type f ! -name '*.dex' | sort | xargs sha256sum | sha256sum)" ]
n=$(ls stock/classes*.dex | wc -l)
[ "$(ls patched/classes*.dex | wc -l)" -eq $((n + 1)) ]
P='Lcom/android/providers/contacts/PopcanVisibility;'
changed=0
for d in patched/classes*.dex; do
  "$BT/dexdump" "$d" >/dev/null
  if [ -f "stock/$(basename "$d")" ] && ! cmp -s "$d" "stock/$(basename "$d")"; then
    changed=$((changed + 1))
    "$BT/dexdump" -d "$d" > dump.txt
    S='Ljava/lang/String;'
    U='Landroid/net/Uri;'
    V='Landroid/content/ContentValues;'
    CP='Lcom/android/providers/contacts/ContactsProvider2;'
    DB='Landroid/database/sqlite/SQLiteDatabase;'
    for call in \
      "$P.onCreate:(${CP})Z" \
      "$P.call:(${CP}${S}${S}Landroid/os/Bundle;)Landroid/os/Bundle;" \
      "$P.openAssetFileLocal:(${CP}${U}${S})Landroid/content/res/AssetFileDescriptor;" \
      "$P.query:(${CP}${U}[${S}${S}[${S}${S}Landroid/os/CancellationSignal;)Landroid/database/Cursor;" \
      "$P.insertInTransaction:(${CP}${U}${V})${U}" \
      "$P.updateInTransaction:(${CP}${U}${V}${S}[${S})I" \
      "$P.deleteInTransaction:(${CP}${U}${S}[${S})I" \
      "$P.updateRawContacts:(${CP}${V}${S}[${S}ZZ)I" \
      "$P.deleteRawContact:(${CP}JJZ)I" \
      "$P.onOpen:(Lcom/android/providers/contacts/ContactsDatabaseHelper;${DB})V" \
      "$P.onConfigure:(Lcom/android/providers/contacts/ContactsDatabaseHelper;${DB})V" \
      "$P.query:(Lcom/android/providers/contacts/CallLogProvider;${U}[${S}${S}[${S}${S})Landroid/database/Cursor;"; do
      grep -F "invoke-static/range" dump.txt | grep -cF "$call" | grep -qx 1
    done
    for m in ContactsProvider2.onCreateStock ContactsProvider2.callStock ContactsProvider2.openAssetFileLocalStock ContactsProvider2.queryStock \
      ContactsProvider2.insertInTransactionStock ContactsProvider2.updateInTransactionStock ContactsProvider2.deleteInTransactionStock \
      ContactsProvider2.updateRawContactsStock ContactsProvider2.deleteRawContactStock ContactsDatabaseHelper.onOpenStock CallLogProvider.queryStock; do
      grep -qF "com.android.providers.contacts.$m:" dump.txt
    done
  fi
done
[ "$changed" -eq 1 ]
"$BT/dexdump" "patched/classes$((n + 1)).dex" | grep -q "Class descriptor  : '$P'"
cd .. && rm -rf check
chmod 755 /out && chmod 644 /out/ContactsProvider.apk
