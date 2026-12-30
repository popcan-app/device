#!/bin/sh
# Removes the system apps Popcan replaces or doesn't need from the root file
# system in $1; fails when one of them is gone upstream, so the list stays true.
set -eu
cd "$1"
for d in \
  system/app/BasicDreams system/app/BluetoothMidiService system/app/BookmarkProvider system/app/EasterEgg \
  system/app/PrintRecommendationService system/app/PrintSpooler system/app/SecureElement system/app/SimAppDialog system/app/Traceur \
  system/app/WallpaperBackup \
  system/priv-app/BuiltInPrintService system/priv-app/DeviceAsWebcam system/priv-app/DeviceDiagnostics \
  system/priv-app/DynamicSystemInstallationService system/priv-app/LiveWallpapersPicker system/priv-app/LocalTransport system/priv-app/ManagedProvisioning \
  system/priv-app/MtpService system/priv-app/MusicFX system/priv-app/TeleService \
  system/product/app/Browser2 system/product/app/Calendar system/product/app/Camera2 system/product/app/DeskClock \
  system/product/app/Gallery2 system/product/app/LatinIME system/product/app/Music \
  system/product/app/PhotoTable system/product/app/QuickSearchBox \
  system/product/priv-app/SettingsIntelligence \
  system/system_ext/app/AccessibilityMenu system/system_ext/app/WAPPushManager \
  system/system_ext/priv-app/AvatarPicker system/system_ext/priv-app/Launcher3QuickStep \
  system/system_ext/priv-app/Provision system/system_ext/priv-app/WallpaperCropper; do
  test -d "$d" || { echo "prune: $d is missing upstream" >&2; exit 1; }
  rm -rf "$d"
done
for f in $(grep -rlE 'package="(com.android.launcher3|com.android.inputmethod.latin|com.android.provision|com.android.managedprovisioning|com.android.wallpapercropper|com.android.mtp|com.android.dynsystem|com.android.traceur|com.android.settings.intelligence|com.android.avatarpicker|com.android.phone)"' system/etc/permissions system/system_ext/etc/permissions system/product/etc/permissions 2>/dev/null); do
  if [ "$(grep -c '<privapp-permissions ' "$f")" = 1 ]; then rm "$f"; fi
done
test -d system/priv-app/ContactsProvider/oat || { echo "prune: ContactsProvider has no oat upstream" >&2; exit 1; }
test -d system/priv-app/DownloadProvider/oat || { echo "prune: DownloadProvider has no oat upstream" >&2; exit 1; }
test -d system/priv-app/CalendarProvider/oat || { echo "prune: CalendarProvider has no oat upstream" >&2; exit 1; }
rm -rf system/product/app/webview/oat system/product/app/webview/lib \
  system/priv-app/ContactsProvider/oat system/priv-app/CalendarProvider/oat system/priv-app/DownloadProvider/oat \
  system/framework/oat/*/services.* system/framework/*/boot* system/framework/boot*.vdex
find system -path '*/oat/*/*.odex' -delete
# Popcan draws with ANGLE on SwiftShader (vulkan.pastel), so the drivers of real GPUs go.
for f in vendor/lib64/hw/vulkan.pastel.so vendor/lib64/dri vendor/lib64/egl/libEGL_mesa.so vendor/lib64/hw/vulkan.radeon.so \
  vendor/lib64/hw/gralloc.gbm.so vendor/lib64/hw/gralloc.cros.so vendor/lib64/libgbm.so.1 vendor/lib64/libglapi.so.0 \
  vendor/lib64/libdrm.so.2 system/lib64/vulkan.lvp.so; do
  test -e "$f" || { echo "prune: $f is missing upstream" >&2; exit 1; }
done
find vendor/lib64/hw -name 'vulkan.*.so' ! -name vulkan.pastel.so -delete
rm -rf vendor/lib64/dri vendor/lib64/egl/lib*_mesa.so vendor/lib64/hw/gralloc.gbm.so vendor/lib64/hw/gralloc.cros.so \
  vendor/lib64/libgbm.so.1 vendor/lib64/libglapi.so.0 vendor/lib64/libdrm.so.2 vendor/lib64/libdrm_*.so.* system/lib64/vulkan.lvp.so
for f in vendor/bin/hw/android.hardware.bluetooth@1.1-service.sim vendor/etc/init/android.hardware.bluetooth@1.1-service.sim.rc; do
  test -f "$f" || { echo "prune: $f is missing upstream" >&2; exit 1; }
  rm "$f"
done
test -h adb_keys || { echo "prune: /adb_keys is missing upstream" >&2; exit 1; }
for f in system/apex/com.android.adbd* system/lib64/libadbd_auth.so system/lib64/libadbd_fs.so; do
  test -e "$f" || { echo "prune: $f is missing upstream" >&2; exit 1; }
  rm -rf "$f"
done
rm adb_keys
# What a debug build of Android adds: root shells, tools that make the system writable, and triggers of its own.
for f in system/xbin/su system/xbin/overlay_remounter system/bin/remount system/bin/set-verity-state system/bin/enable-verity system/bin/disable-verity \
  system/bin/clean_scratch_files system/etc/init/clean_scratch_files.rc system/etc/init/llkd-debuggable.rc \
  system/etc/init/bootstat-debug.rc; do
  test -e "$f" || test -h "$f" || { echo "prune: $f is missing upstream" >&2; exit 1; }
  rm "$f"
done
suid=$(find system vendor -type f -perm /6000)
[ -z "$suid" ] || { echo "prune: programs that take another user's rights: $suid" >&2; exit 1; }
chmod 755 system/priv-app/PopcanDevice system/app/PopcanPrint system/priv-app/GmsCore system/priv-app/FakeStore system/priv-app/PopcanStore system/product/app/Chromium system/etc/popcan system/etc/popcan/LICENSES system/etc/default-permissions
bad=$(find system vendor -type d ! -perm -0001 ! -path system/xbin ! -path vendor/lost+found)
[ -z "$bad" ] || { echo "prune: directories others can't enter: $bad" >&2; exit 1; }
test -f system/product/app/webview/webview.apk
test -f system/product/app/Chromium/Chromium.apk
test -f system/priv-app/PopcanDevice/PopcanDevice.apk
test -f system/app/PopcanPrint/PopcanPrint.apk
test -f system/priv-app/GmsCore/GmsCore.apk
test -f system/priv-app/FakeStore/FakeStore.apk
test -f system/priv-app/PopcanStore/PopcanStore.apk
