#!/bin/sh
# Fails the build when the Chromium of the image doesn't take one of the policies in PopcanBrowser.java any more.
set -eu
apk=$1 source=$2
id=$(aapt2 dump xmltree --file AndroidManifest.xml "$apk" | grep -A 1 '"android.content.APP_RESTRICTIONS"' | sed -n 's/.*:resource([^)]*)=@\(0x[0-9a-f]*\).*/\1/p')
[ -n "$id" ] || { echo "policies: $apk names no restrictions" >&2; exit 1; }
file=$(aapt2 dump resources "$apk" | grep -A 1 "resource $id " | sed -n 's/.*(file) \([^ ]*\).*/\1/p' | head -1)
aapt2 dump xmltree --file "$file" "$apk" > /tmp/restrictions
sed -n 's/^ *Map\.entry("\([A-Za-z]*\)", \([^)]*\)).*/\1 \2/p' "$source" > /tmp/policies
[ "$(grep -c 'Map\.entry(' "$source")" = "$(wc -l < /tmp/policies)" ] && [ -s /tmp/policies ] || { echo "policies: a line of $source is not understood" >&2; exit 1; }
while read -r name value; do
  case $value in
    true|false) type=1 ;;
    '"['*) type=6 ;;
    *) type=2 ;;
  esac
  grep -F -A 3 "key(0x010101e8)=\"$name\"" /tmp/restrictions | grep -m 1 restrictionType | grep -q "=$type\$" ||
    { echo "policies: this Chromium has no policy $name of type $type" >&2; exit 1; }
done < /tmp/policies
rm -f /tmp/restrictions /tmp/policies
