#!/bin/sh
set -eu
BT=/w/build-tools
JAR=/w/platform/android.jar
W=/w/services
LIBS="$W/lib/smali-dexlib2.jar:$W/lib/guava.jar"
cd "$W"
rm -rf stubs-classes helper-classes helper-dex patch-classes test-classes framework-bt.jar
mkdir -p stubs-classes helper-classes helper-dex patch-classes test-classes /out
if [ -f /in/bt/com.android.bt.apex ]; then
  unzip -q /in/bt/com.android.bt.apex apex_payload.img
  debugfs -R 'dump /javalib/framework-bluetooth.jar framework-bt.jar' apex_payload.img >/dev/null 2>&1
  rm -f apex_payload.img
elif [ -f /in/bt/javalib/framework-bluetooth.jar ]; then
  cp /in/bt/javalib/framework-bluetooth.jar framework-bt.jar
else
  echo "services/build.sh: framework-bluetooth.jar missing in /in/bt" >&2
  exit 1
fi
javac -nowarn --release 11 -encoding UTF-8 -cp "$JAR" -d stubs-classes $(find stubs -name '*.java')
javac -nowarn --release 11 -encoding UTF-8 -cp "stubs-classes:$JAR" -d helper-classes $(find src -name '*.java')
javac --release 11 -encoding UTF-8 -cp "stubs-classes:$JAR:helper-classes" -d test-classes PopcanMockLogicTest.java PopcanInstallsTest.java PopcanServicesTest.java PopcanStorageTest.java
java -cp "test-classes:helper-classes:stubs-classes:$JAR" com.android.server.PopcanMockLogicTest
java -cp "test-classes:helper-classes:stubs-classes:$JAR" com.android.server.pm.PopcanServicesTest
java -cp "test-classes:helper-classes:stubs-classes:$JAR" com.android.server.pm.PopcanInstallsTest
java -cp "test-classes:helper-classes:stubs-classes:$JAR" com.android.server.storage.PopcanStorageTest
rm -rf test-classes
java -cp "$BT/lib/d8.jar" com.android.tools.r8.D8 --release --min-api 28 --lib "$JAR" --classpath stubs-classes \
  --output helper-dex $(find helper-classes -name '*.class')
javac --release 21 -encoding UTF-8 -cp "$LIBS" -d patch-classes Patch.java
java -cp "patch-classes:$LIBS" Patch /in/services.jar helper-dex/classes.dex unaligned.jar /in/framework.jar framework-bt.jar
"$BT/zipalign" -f 4 unaligned.jar /out/services.jar
"$BT/zipalign" -c 4 /out/services.jar
rm -f unaligned.jar framework-bt.jar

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
one 'invoke-virtual {v1}, Lcom/android/server/display/VirtualDisplayAdapter$VirtualDisplayDevice;.getDisplayDeviceInfoLockedBase:()Lcom/android/server/display/DisplayDeviceInfo;'
one 'invoke-static {v0}, Lcom/android/server/display/PopcanDisplays;.keepOn:(Lcom/android/server/display/DisplayDeviceInfo;)Lcom/android/server/display/DisplayDeviceInfo;'
one 'invoke-static {}, Lcom/android/server/pm/UserTypeFactory;.getDefaultTypeProfileCloneBase:()Lcom/android/server/pm/UserTypeDetails$Builder;'
one 'invoke-static {v0}, Lcom/android/server/pm/PopcanProfiles;.cloneBuilder:(Lcom/android/server/pm/UserTypeDetails$Builder;)Lcom/android/server/pm/UserTypeDetails$Builder;'
one 'invoke-virtual {v1, v2, v3}, Lcom/android/server/pm/UserManagerService;.getApplicationRestrictionsForUserBase:(Ljava/lang/String;I)Landroid/os/Bundle;'
one 'invoke-static {v0, v2}, Lcom/android/server/pm/PopcanBrowser;.restrictions:(Landroid/os/Bundle;Ljava/lang/String;)Landroid/os/Bundle;'
one 'invoke-virtual {v1, v2, v3}, Lcom/android/server/clipboard/ClipboardService;.getIntendingUserIdBase:(Ljava/lang/String;I)I'
one 'invoke-static {v0, v3}, Lcom/android/server/clipboard/PopcanClipboard;.intendingUser:(II)I'
one 'invoke-virtual {v1, v2}, Lcom/android/server/clipboard/ClipboardService;.getRelatedProfilesBase:(I)Ljava/util/List;'
one 'invoke-static {v0, v2}, Lcom/android/server/clipboard/PopcanClipboard;.relatedProfiles:(Ljava/util/List;I)Ljava/util/List;'
one 'invoke-static {v3, v5}, Lcom/android/server/clipboard/PopcanClipboard;.allowCrossUser:(Ljava/lang/String;I)Z'
one 'invoke-virtual/range {v1, v2, v3, v4, v5, v6, v7, v8}, Lcom/android/server/clipboard/ClipboardService;.clipboardAccessAllowedBase:(ILjava/lang/String;Ljava/lang/String;IIIZ)Z'
one 'invoke-static {v4, v2}, Lcom/android/server/clipboard/PopcanClipboard;.allowCrossUser:(Ljava/lang/String;I)Z'
one 'invoke-virtual {v1, v2, v3, v4}, Lcom/android/server/clipboard/ClipboardService;.addActiveOwnerLockedBase:(IILjava/lang/String;)V'
one 'invoke-virtual/range {v1, v2, v3, v4, v5}, Lcom/android/server/location/LocationManagerService;.getLastLocationBase:(Ljava/lang/String;Landroid/location/LastLocationRequest;Ljava/lang/String;Ljava/lang/String;)Landroid/location/Location;'
one 'invoke-static {v0, v2}, Lcom/android/server/location/PopcanLocation;.forCaller:(Landroid/location/Location;Ljava/lang/String;)Landroid/location/Location;'
one 'invoke-static {v1, v2}, Lcom/android/server/PopcanBluetooth;.tryStart:(Lcom/android/server/SystemServiceManager;Ljava/lang/String;)Lcom/android/server/SystemService;'
one 'invoke-virtual {v1, v2, v3}, Lcom/android/server/SystemServiceManager;.startServiceFromJarBase:(Ljava/lang/String;Ljava/lang/String;)Lcom/android/server/SystemService;'
one 'invoke-virtual {v1}, Lcom/android/server/TelephonyRegistry;.systemRunningBase:()V'
one 'invoke-static {v1}, Lcom/android/server/PopcanTelephony;.onTelephonyRegistryRunning:(Lcom/android/server/TelephonyRegistry;)V'
one 'invoke-static {v0, v1, v2, v3}, Lcom/android/server/pm/ScanPackageUtils;.applyPolicyBase:(Lcom/android/internal/pm/parsing/pkg/ParsedPackage;ILcom/android/server/pm/pkg/AndroidPackage;Z)V'
one 'invoke-static {v0}, Lcom/android/server/pm/PopcanServices;.scanned:(Lcom/android/internal/pm/parsing/pkg/ParsedPackage;)V'
one 'invoke-virtual {v0}, Lcom/android/server/pm/PackageManagerService;.systemReadyBase:()V'
one 'invoke-static {}, Lcom/android/server/pm/PopcanServices;.ready:()V'
one 'invoke-static {v2}, Lcom/android/server/pm/PopcanServices;.ignores:(Ljava/util/List;)Z'
one 'invoke-virtual {v1, v2, v3, v4}, Lcom/android/server/pm/PackageManagerService;.setEnabledSettingsBase:(Ljava/util/List;ILjava/lang/String;)V'
one 'invoke-virtual/range {v1, v2, v3, v4, v5, v6}, Lcom/android/server/pm/PackageInstallerService;.createSessionInternalBase:(Landroid/content/pm/PackageInstaller$SessionParams;Ljava/lang/String;Ljava/lang/String;II)I'
one 'invoke-static {v2, v5}, Lcom/android/server/pm/PopcanInstalls;.created:(Landroid/content/pm/PackageInstaller$SessionParams;I)V'
one 'invoke-static {v1}, Lcom/android/server/storage/PopcanStorage;.unlocking:(I)V'
one 'invoke-virtual {v0, v1}, Lcom/android/server/storage/StorageSessionController;.onUnlockUserBase:(I)V'
one 'Lcom/android/server/storage/PopcanStorage;.endSession:(Lcom/android/server/storage/StorageUserConnection;Ljava/lang/String;)V'
one 'invoke-static {v1}, Lcom/android/server/storage/PopcanStorage;.stopping:(I)V'
one 'Lcom/android/server/StorageManagerService;.onUserStoppedBase:(I)V'
one 'invoke-static {v0, v1}, Lcom/android/server/storage/PopcanStorage;.stateChanged:(Lcom/android/server/storage/StorageSessionController;Lcom/android/server/storage/ImmutableVolumeInfo;)V'
grep -qF 'com.android.server.storage.StorageSessionController.notifyVolumeStateChangedBase:(Lcom/android/server/storage/ImmutableVolumeInfo;)V' dump.txt
grep -qF 'Lcom/android/server/storage/StorageUserConnection;.removeSessionAndWait:(Ljava/lang/String;)V' dump.txt
grep -A 12 "name          : 'getTouchOcclusionMode'" dump.txt | grep -q '|0000: const/4 v0, #int 2'
for m in 'freezeBinder:(IZI)I' 'getBinderFreezeInfo:(I)I' 'isFreezerSupported:()Z'; do
  grep -F -A 2 "|[" dump.txt | grep -F -A 2 "] com.android.server.am.Freezer.$m" | tail -2 | cut -d'|' -f2 | tr '\n' ' ' |
    grep -q '^0000: const/4 v0, #int 0 .*0001: return v0'
done
for m in 'PrintManagerService$PrintManagerImpl.handleUserUnlocked:(I)V' 'UserState.prunePrintServices:()V'; do
  grep -F -A 1 "|[" dump.txt | grep -F -A 1 "] com.android.server.print.$m" | tail -1 | cut -d'|' -f2 | grep -q '^0000: return-void'
done
if grep -E 'invoke.*Lcom/android/server/am/Freezer;\.native' dump.txt; then echo "services/build.sh: something still asks the binder driver to freeze by pid" >&2; exit 1; fi
grep -q "com.android.server.pm.ComputerEngine.generatePackageInfoBase:(Lcom/android/server/pm/pkg/PackageStateInternal;JI)Landroid/content/pm/PackageInfo;" dump.txt
grep -q 'com.android.server.wm.Dimmer$DimState.makeDimLayerBase:()Landroid/view/SurfaceControl;' dump.txt
helpers="patched/classes$((n + 1)).dex"
for cls in \
  SignatureOverride PopcanServices PopcanInstalls PopcanBrowser PopcanTouches PopcanDisplays PopcanProfiles PopcanClipboard PopcanLocation PopcanStorage \
  ../PopcanBluetooth ../PopcanTelephony ../PopcanBluetoothManagerStub ../PopcanBluetoothAdapterStub \
  ../PopcanBluetoothScanStub ../PopcanBluetoothGattStub ../PopcanTelephonyStub ../PopcanSubStub ../PopcanPhoneSubInfoStub; do
  case "$cls" in
    SignatureOverride) desc="Lcom/android/server/pm/SignatureOverride;" ;;
    PopcanServices) desc="Lcom/android/server/pm/PopcanServices;" ;;
    PopcanInstalls) desc="Lcom/android/server/pm/PopcanInstalls;" ;;
    PopcanBrowser) desc="Lcom/android/server/pm/PopcanBrowser;" ;;
    PopcanTouches) desc="Lcom/android/server/wm/PopcanTouches;" ;;
    PopcanDisplays) desc="Lcom/android/server/display/PopcanDisplays;" ;;
    PopcanProfiles) desc="Lcom/android/server/pm/PopcanProfiles;" ;;
    PopcanClipboard) desc="Lcom/android/server/clipboard/PopcanClipboard;" ;;
    PopcanLocation) desc="Lcom/android/server/location/PopcanLocation;" ;;
    PopcanStorage) desc="Lcom/android/server/storage/PopcanStorage;" ;;
    ../*) desc="Lcom/android/server/${cls#../};" ;;
  esac
  "$BT/dexdump" "$helpers" | grep -q "Class descriptor  : '$desc'"
done
cd .. && rm -rf check
chmod 755 /out && chmod 644 /out/services.jar
