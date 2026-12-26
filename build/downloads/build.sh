#!/bin/sh
# Builds /out/DownloadProvider.apk: the image's DownloadProvider whose one
# Network.openConnection goes through PopcanDownloads (a download takes the way
# of the app that asked), signed again with the media key it had.
set -eu
BT=/w/build-tools
JAR=/w/platform/android.jar
W=/w/downloads
LIBS="$W/lib/smali-dexlib2.jar:$W/lib/guava.jar"
cd "$W"
rm -rf stubs-classes helper-classes helper-dex patch-classes check
mkdir -p stubs-classes helper-classes helper-dex patch-classes /out
javac -nowarn --release 11 -encoding UTF-8 -cp "$JAR" -d stubs-classes $(find stubs -name '*.java')
javac -nowarn --release 17 -encoding UTF-8 -cp "stubs-classes:$JAR" -d helper-classes $(find src -name '*.java')
java -cp "$BT/lib/d8.jar" com.android.tools.r8.D8 --release --min-api 28 --lib "$JAR" --classpath stubs-classes \
  --output helper-dex $(find helper-classes -name '*.class')
javac --release 21 -encoding UTF-8 -cp "$LIBS" -d patch-classes Patch.java
java -cp "patch-classes:$LIBS" Patch /in/DownloadProvider.apk helper-dex/classes.dex unaligned.apk
"$BT/zipalign" -f -p 4 unaligned.apk aligned.apk
apksigner sign --key /key/media.pk8 --cert /key/media.x509.pem --v1-signing-enabled false --v2-signing-enabled false \
  --v3-signing-enabled true --out /out/DownloadProvider.apk aligned.apk
rm -f unaligned.apk aligned.apk /out/DownloadProvider.apk.idsig
"$BT/zipalign" -c -p 4 /out/DownloadProvider.apk
for apk in /in/DownloadProvider.apk /out/DownloadProvider.apk; do
  apksigner verify --print-certs "$apk" | grep -q "Signer #1 certificate SHA-256 digest: $MEDIA_CERT_DIGEST"
done
[ "$(aapt2 dump packagename /out/DownloadProvider.apk)" = com.android.providers.downloads ]

mkdir check && cd check
unzip -q /in/DownloadProvider.apk -d stock
unzip -q /out/DownloadProvider.apk -d patched
rm -rf stock/META-INF patched/META-INF
[ "$(cd stock && find . -type f ! -name '*.dex' | sort | xargs sha256sum | sha256sum)" = \
  "$(cd patched && find . -type f ! -name '*.dex' | sort | xargs sha256sum | sha256sum)" ]
[ "$(ls patched/classes*.dex | wc -l)" -eq 2 ]
code() { "$BT/dexdump" -d "$1" | sed -n 's/.*|[0-9a-f]*: //p' | sed 's/ *\/\/ .*//' | grep -v '^const-string'; }
code stock/classes.dex > stock.txt
code patched/classes.dex > patched.txt
diff stock.txt patched.txt > changed.txt && exit 1
grep '^[<>]' changed.txt > lines.txt
[ "$(wc -l < lines.txt)" -eq 2 ]
grep -qxE '< invoke-virtual (\{v[0-9]+, v[0-9]+\}), Landroid/net/Network;\.openConnection:\(Ljava/net/URL;\)Ljava/net/URLConnection;' lines.txt
grep -qxE '> invoke-static (\{v[0-9]+, v[0-9]+\}), Lcom/android/providers/downloads/PopcanDownloads;\.open:\(Landroid/net/Network;Ljava/net/URL;\)Ljava/net/URLConnection;' lines.txt
if grep -E 'Ljava/net/(URL;\.open|Socket;|DatagramSocket;)|Landroid/net/Network;\.(open|getSocketFactory|getAllByName)' patched.txt; then
  echo "downloads: the provider opens connections of its own" >&2
  exit 1
fi
"$BT/dexdump" patched/classes2.dex | grep -q "Class descriptor  : 'Lcom/android/providers/downloads/PopcanDownloads;'"
"$BT/dexdump" -f patched/classes.dex > names.txt
names() { grep -A1 -F "(in Lcom/android/providers/downloads/$1;)" names.txt | grep -qF "'$2'"; }
names DownloadThread mInfoDelta
names 'DownloadThread$DownloadInfoDelta' mNumFailed
cd .. && rm -rf check
chmod 755 /out && chmod 644 /out/DownloadProvider.apk
