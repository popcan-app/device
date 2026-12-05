#!/system/bin/sh
# Seeds DeviceConfig on a fresh data volume, before system_server reads it,
# so AppSearch's contacts indexer never copies contacts past the per-app
# visibility filter. Later boots keep the setting; the system app sets it too.
dir=/data/system/users/0
f=$dir/settings_config.xml
[ -e "$f" ] && exit 0
mkdir -p "$dir" || exit 1
chown system:system /data/system/users "$dir"
chmod 0775 /data/system/users
chmod 0700 "$dir"
printf '%s\n' "<?xml version='1.0' encoding='utf-8' standalone='yes' ?>" \
  '<settings version="-1">' \
  '<setting id="0" name="appsearch/contacts_indexer_enabled" value="false" package="android" defaultValue="false" defaultSysSet="true" preserve_in_restore="true" />' \
  '</settings>' > "$f.tmp" || exit 1
chown system:system "$f.tmp"
chmod 0600 "$f.tmp"
mv "$f.tmp" "$f"
log -t popcan-contacts "contacts indexer off on a fresh volume"
