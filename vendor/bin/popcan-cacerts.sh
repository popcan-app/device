#!/system/bin/sh
# Adds the CA certificates popcan-init staged from POPCAN_CA_CERTS to the
# system trust store for this boot (copies of the store's directories with
# them added are bound over the originals before zygote starts) and to user
# 0's added CAs, which Chromium trusts; the device app approves those.
src=/dev/.popcan-ca
user=/data/misc/user/0/cacerts-added
owned=/data/system/popcan-ca-user.list
if [ -f "$owned" ]; then
  while IFS= read -r a; do rm -f "$user/$a"; done <"$owned"
  rm -f "$owned"
fi
rm -f /dev/.popcan-ca-user
[ -d "$src" ] || exit 0
n=0
for dir in /apex/com.android.conscrypt/cacerts /system/etc/security/cacerts; do
  [ -d "$dir" ] || continue
  n=$((n + 1))
  work=/dev/.popcan-ca-store$n
  rm -rf "$work"
  mkdir -p "$work"
  cp -p "$dir"/* "$work"/
  for f in "$src"/*; do
    hash=$(basename "$f")
    hash=${hash%.*}
    i=0
    while [ -e "$work/$hash.$i" ] && ! cmp -s "$f" "$work/$hash.$i"; do i=$((i + 1)); done
    cp "$f" "$work/$hash.$i"
  done
  chown -R root:root "$work"
  chmod 755 "$work"
  chmod 644 "$work"/*
  label=$(ls -Zd "$dir" | cut -d' ' -f1)
  chcon -R "$label" "$work" 2>/dev/null
  mount --bind "$work" "$dir" || exit 1
  log -t popcan-cacerts "$(ls "$src" | wc -l) certificates added to $dir"
done
mkdir -p "$user"
chown 1000:9997 /data/misc/user/0
chmod 750 /data/misc/user/0
chown 1000:1000 "$user"
chmod 755 "$user"
for f in "$src"/*; do
  hash=$(basename "$f")
  hash=${hash%.*}
  i=0
  while [ -e "$user/$hash.$i" ] && ! cmp -s "$f" "$user/$hash.$i"; do i=$((i + 1)); done
  if [ ! -e "$user/$hash.$i" ]; then
    cp "$f" "$user/$hash.$i"
    chown 1000:1000 "$user/$hash.$i"
    chmod 644 "$user/$hash.$i"
    echo "$hash.$i" >>"$owned"
  fi
  echo "user:$hash.$i" >>/dev/.popcan-ca-user
done
chmod 644 /dev/.popcan-ca-user
