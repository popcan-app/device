# Popcan's Android 16 image: redroid's 64-bit-only base with software video
# encoders, an unprivileged init wrapper, a simulated Wi-Fi, the Popcan system
# app (home, recents, keyboard, control socket), fake fingerprint and face
# HALs, Chromium as the browser and WebView, and the
# system apps Popcan doesn't use removed. What it embeds is pinned in
# versions/16.yaml (cmd/pins turns it into build arguments); linux/amd64 and
# linux/arm64.

ARG REDROID_IMAGE=docker.io/redroid/redroid:16.0.0_64only-latest@sha256:7b1e389bd15f37af3bcd06138f5b2ffa7cfba4332bd5ef54c53e99c2f160a15b
ARG GPU=stock
ARG BLUETOOTH=auto
ARG CAMERA=on
ARG NFC=on
ARG NDK_TRANSLATION=off
ARG GO_IMAGE=docker.io/library/golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f
ARG ALPINE_IMAGE=docker.io/library/alpine:3.22@sha256:2e0b81d60597f449baa56dc25d355367869d2dca4cd57e866f1e2b52af3eb55f
ARG DEBIAN_IMAGE=docker.io/library/debian:trixie-slim@sha256:a29215f6a35e51e22adffa17f89e9d2ef06214e64a2bad10d765c46aea49f11f

FROM ${REDROID_IMAGE} AS redroid

FROM --platform=linux/amd64 ${DEBIAN_IMAGE} AS sdk
ARG NDK=r28c
ARG NDK_SHA256=dfb20d396df28ca02a8c708314b814a4d961dc9074f9a161932746f815aa552f
ARG BUILD_TOOLS_ZIP=build-tools_r35_linux.zip
ARG BUILD_TOOLS_SHA256=bd3a4966912eb8b30ed0d00b0cda6b6543b949d5ffe00bea54c04c81e1561d88
ARG PLATFORM_ZIP=platform-36_r02.zip
ARG PLATFORM_SHA256=37607369a28c5b640b3a7998868d45898ebcb777565a0e85f9acf36f29631d2e
ARG AAPT2_VERSION=8.13.2-14304508
ARG AAPT2_SHA256=839609d6d776d6dd60a02aa577d97193ce3e650cf1deaabf062321e23bbd6bf6
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl unzip zip git python3 e2fsprogs fdisk \
      openjdk-21-jdk-headless && rm -rf /var/lib/apt/lists/*
WORKDIR /w
RUN set -eux; \
    curl -fsSLo ndk.zip "https://dl.google.com/android/repository/android-ndk-$NDK-linux.zip"; \
    echo "$NDK_SHA256  ndk.zip" | sha256sum -c -; \
    unzip -q ndk.zip; mv "android-ndk-$NDK" ndk; rm ndk.zip; \
    curl -fsSLo bt.zip "https://dl.google.com/android/repository/$BUILD_TOOLS_ZIP"; \
    echo "$BUILD_TOOLS_SHA256  bt.zip" | sha256sum -c -; \
    unzip -q bt.zip; mv android-15 build-tools; rm bt.zip; \
    curl -fsSLo platform.zip "https://dl.google.com/android/repository/$PLATFORM_ZIP"; \
    echo "$PLATFORM_SHA256  platform.zip" | sha256sum -c -; \
    unzip -q platform.zip 'android-36/android.jar'; mv android-36 platform; rm platform.zip; \
    curl -fsSLo aapt2.jar "https://dl.google.com/android/maven2/com/android/tools/build/aapt2/$AAPT2_VERSION/aapt2-$AAPT2_VERSION-linux.jar"; \
    echo "$AAPT2_SHA256  aapt2.jar" | sha256sum -c -; \
    unzip -q aapt2.jar aapt2 -d /usr/local/bin; rm aapt2.jar; chmod 755 /usr/local/bin/aapt2; \
    printf '#!/bin/sh\nexec java -jar /w/build-tools/lib/apksigner.jar "$@"\n' > /usr/local/bin/apksigner; \
    chmod 755 /usr/local/bin/apksigner

FROM sdk AS aosp
ARG AOSP_TAG=android-15.0.0_r1
ARG INTERFACES_COMMIT=488942f82bd1bc9ad1cb65a02c71421dc3a6a3d6
ARG MEDIA_COMMIT=0287f16fc74c607c04a9570ee3ae914e1285cd2c
ARG NATIVE_COMMIT=f7274fca5e36082674740bc6c976f73c4578d009
ARG CORE_COMMIT=fc7bc8c4bfb4c6095e34ea784509dae56f25b486
ARG AOSP16_TAG=android-16.0.0_r1
ARG INTERFACES16_COMMIT=5688f7eb1e117ed26e642a695de300b7683acb87
RUN set -eux; \
    git clone -q --depth 1 --filter=blob:none --sparse --branch "$AOSP_TAG" https://android.googlesource.com/platform/hardware/interfaces hardware-interfaces; \
    test "$(git -C hardware-interfaces rev-parse HEAD)" = "$INTERFACES_COMMIT"; \
    git -C hardware-interfaces sparse-checkout set camera/provider/aidl camera/device/aidl camera/common/aidl camera/metadata/aidl \
      graphics/common/aidl common/aidl common/fmq/aidl; \
    git clone -q --depth 1 --filter=blob:none --sparse --branch "$AOSP16_TAG" https://android.googlesource.com/platform/hardware/interfaces hardware-interfaces-16; \
    test "$(git -C hardware-interfaces-16 rev-parse HEAD)" = "$INTERFACES16_COMMIT"; \
    git -C hardware-interfaces-16 sparse-checkout set biometrics/fingerprint/aidl biometrics/face/aidl biometrics/common/aidl \
      keymaster/aidl common/aidl sensors/aidl common/fmq/aidl nfc/aidl; \
    git clone -q --depth 1 --filter=blob:none --sparse --branch "$AOSP_TAG" https://android.googlesource.com/platform/system/media media; \
    test "$(git -C media rev-parse HEAD)" = "$MEDIA_COMMIT"; \
    git -C media sparse-checkout set camera private/camera; \
    git clone -q --depth 1 --filter=blob:none --sparse --branch "$AOSP_TAG" https://android.googlesource.com/platform/frameworks/native native; \
    test "$(git -C native rev-parse HEAD)" = "$NATIVE_COMMIT"; \
    git -C native sparse-checkout set libs/binder/ndk/include_cpp libs/binder/ndk/include_platform libs/binder/ndk/include_ndk libs/nativewindow/include; \
    git clone -q --depth 1 --filter=blob:none --sparse --branch "$AOSP_TAG" https://android.googlesource.com/platform/system/core core; \
    test "$(git -C core rev-parse HEAD)" = "$CORE_COMMIT"; \
    git -C core sparse-checkout set libcutils/include/cutils

FROM --platform=linux/amd64 ${DEBIAN_IMAGE} AS mesa-build
ARG MESA_VERSION
ARG MESA_SHA256
ARG API=30
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl unzip xz-utils python3 python3-mako python3-yaml python3-packaging python3-ply \
      gcc g++ meson ninja-build pkgconf glslang-tools bison flex \
      llvm-19-dev libclang-19-dev clang-19 libllvmspirvlib-19-dev spirv-tools libdrm-dev zlib1g-dev libexpat1-dev \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /w
COPY --from=sdk /w/ndk /w/ndk
RUN set -eux; \
    curl -fsSLo mesa.tar.xz "https://archive.mesa3d.org/mesa-$MESA_VERSION.tar.xz"; \
    echo "$MESA_SHA256  mesa.tar.xz" | sha256sum -c -; \
    mkdir mesa; tar -xJf mesa.tar.xz -C mesa --strip-components=1; rm mesa.tar.xz
RUN set -eux; \
    meson setup native mesa --prefix=/opt/mesa-native -Dbuildtype=release \
      -Dplatforms= -Dgallium-drivers= -Dvulkan-drivers=intel -Dopengl=false -Degl=disabled -Dgbm=disabled -Dglx=disabled \
      -Dgles1=disabled -Dgles2=disabled -Dllvm=enabled -Dshared-llvm=enabled \
      -Dmesa-clc=enabled -Dinstall-mesa-clc=true -Dprecomp-compiler=enabled -Dinstall-precomp-compiler=true \
      -Dvalgrind=disabled -Dlibunwind=disabled -Dzstd=disabled; \
    ninja -C native; \
    meson install -C native; \
    rm -rf native
COPY build/android-x86_64.ini /w/
RUN set -eux; \
    export PATH=/opt/mesa-native/bin:$PATH; \
    sed -i "s/@API@/$API/g" android-x86_64.ini; \
    meson setup cross mesa --cross-file android-x86_64.ini -Dbuildtype=release -Dstrip=true -Ddefault_library=static \
      -Dplatforms=android -Dplatform-sdk-version=$API -Dandroid-stub=true -Dandroid-libbacktrace=disabled -Dandroid-strict=false \
      -Dgallium-drivers= -Dvulkan-drivers=amd,intel -Dopengl=false -Degl=disabled -Dgbm=disabled -Dglx=disabled -Dgles1=disabled -Dgles2=disabled \
      -Dllvm=disabled -Dmesa-clc=system -Dprecomp-compiler=system -Dallow-fallback-for=libdrm \
      -Dvalgrind=disabled -Dlibunwind=disabled -Dzstd=disabled -Dvideo-codecs=; \
    ninja -C cross src/amd/vulkan/libvulkan_radeon.so src/intel/vulkan/libvulkan_intel.so; \
    mkdir /out; \
    cp cross/src/amd/vulkan/libvulkan_radeon.so /out/vulkan.radeon.so; \
    cp cross/src/intel/vulkan/libvulkan_intel.so /out/vulkan.intel.so; \
    for f in /out/*.so; do \
      if ndk/toolchains/llvm/prebuilt/linux-x86_64/bin/llvm-readelf -d "$f" | grep NEEDED | grep -v -E '\[lib(c|m|dl|z|log|sync|hardware|nativewindow)\.so\]'; then exit 1; fi; \
    done
RUN set -eux; \
    mkdir -p "/licenses/mesa-$MESA_VERSION"; \
    cp -r mesa/licenses/. mesa/docs/license.rst "/licenses/mesa-$MESA_VERSION/"; \
    test -f "/licenses/mesa-$MESA_VERSION/MIT"

FROM scratch AS vulkan-mesa
COPY --from=mesa-build /out/ /

FROM scratch AS vulkan-stock

FROM vulkan-${GPU} AS vulkan-amd64
FROM scratch AS vulkan-arm64
FROM vulkan-${TARGETARCH} AS vulkan

FROM scratch AS vulkan-licenses-mesa
COPY --from=mesa-build /licenses/ /

FROM scratch AS vulkan-licenses-stock

FROM vulkan-licenses-${GPU} AS vulkan-licenses-amd64
FROM scratch AS vulkan-licenses-arm64
FROM vulkan-licenses-${TARGETARCH} AS vulkan-licenses

FROM aosp AS camera-build
ARG TARGETARCH
ARG STB_COMMIT=003501f6d7a8668ce8b6d875e34dd97ad0d5d5b5
ARG STB_SHA256=cbd5f0ad7a9cf4468affb36354a1d2338034f2c12473cf1a8e32053cb6914a05
RUN set -eux; \
    mkdir -p src; \
    curl -fsSLo src/stb_image_write.h "https://raw.githubusercontent.com/nothings/stb/$STB_COMMIT/stb_image_write.h"; \
    echo "$STB_SHA256  src/stb_image_write.h" | sha256sum -c -
COPY build/camera/hal.cpp /w/src/
COPY build/camera/include/ /w/src/include/
COPY build/camera/build.sh /w/
RUN sh /w/build.sh compile
COPY --from=redroid /system/lib64/libbinder_ndk.so /system/lib64/libnativewindow.so /system/lib64/liblog.so /w/lib/
RUN sh /w/build.sh link

FROM scratch AS camera-on
COPY --from=camera-build /out/bin/ /bin/
COPY build/camera/android.hardware.camera.provider-popcan.rc /etc/init/
COPY build/camera/android.hardware.camera.provider-popcan.xml /etc/vintf/manifest/
COPY build/camera/android.hardware.camera.xml /etc/permissions/
COPY build/camera/media_profiles_V1_0.xml /etc/

FROM scratch AS camera-off

FROM camera-${CAMERA} AS camera

FROM sdk AS gralloc-build
ARG TARGETARCH
COPY build/gralloc/gralloc.c build/gralloc/build.sh /w/
RUN sh /w/build.sh

FROM scratch AS gralloc
COPY --from=gralloc-build /out/ /

FROM aosp AS biometrics-build
ARG TARGETARCH
RUN rm -rf hardware-interfaces && mv hardware-interfaces-16 hardware-interfaces
COPY --from=redroid /system/lib64/libbinder_ndk.so /system/lib64/liblog.so /w/lib/
COPY build/camera/include/ /w/src/include/
COPY build/biometrics/bridge.h build/biometrics/fingerprint.cpp build/biometrics/face.cpp /w/src/
COPY build/biometrics/build.sh /w/
RUN sh /w/build.sh

FROM aosp AS sensors-build
ARG TARGETARCH
RUN rm -rf hardware-interfaces && mv hardware-interfaces-16 hardware-interfaces
COPY --from=redroid /system/lib64/libbinder_ndk.so /system/lib64/liblog.so /w/lib/
COPY build/camera/include/ /w/src/include/
COPY build/sensors/sensors.cpp /w/src/
COPY build/sensors/build.sh /w/
RUN sh /w/build.sh

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS nfc-test
RUN apt-get update && apt-get install -y --no-install-recommends g++ && rm -rf /var/lib/apt/lists/*
COPY build/nfc/controller.h build/nfc/controller.cpp build/nfc/controller_test.cpp /src/
RUN g++ -std=c++20 -O1 -Wall -Wextra -Werror -o /nfc-test /src/controller.cpp /src/controller_test.cpp && /nfc-test > /passed

FROM aosp AS nfc-build
ARG TARGETARCH
RUN rm -rf hardware-interfaces && mv hardware-interfaces-16 hardware-interfaces
COPY --from=nfc-test /passed /w/nfc-test-passed
RUN --mount=type=bind,from=redroid,source=/system/apex,target=/apex ls /apex | grep -qE '^com\.android\.nfcservices(\.c?apex)?$'
COPY --from=redroid /system/lib64/libbinder_ndk.so /system/lib64/liblog.so /w/lib/
COPY build/camera/include/ /w/src/include/
COPY build/nfc/nfc.cpp build/nfc/controller.h build/nfc/controller.cpp /w/src/
COPY build/nfc/build.sh /w/
RUN sh /w/build.sh

FROM scratch AS nfc-on
COPY --from=nfc-build /out/bin/ /bin/
COPY build/nfc/android.hardware.nfc-popcan.rc /etc/init/
COPY build/nfc/android.hardware.nfc-popcan.xml /etc/vintf/manifest/
COPY build/nfc/android.hardware.nfc.xml /etc/permissions/
COPY build/nfc/libnfc-nci.conf /etc/

FROM scratch AS nfc-off

FROM nfc-${NFC} AS nfc

FROM sdk AS apps-build
ARG AOSP_BUILD_TAG=android-16.0.0_r1
ARG PLATFORM_PK8_SHA256=1ad8ef556870edb70f69a9d3c112544c07de5162ba440d84d33f8bb0c5962875
ARG PLATFORM_CERT_SHA256=9837de028f460c35cc8d3fa45f14eecce30f6fbfe4b93d399aef1acb80c20d14
ARG PLATFORM_CERT_DIGEST=c8a2e9bccf597c2fb6dc66bee293fc13f2fc47ec77bc6b2b0d52c11f51192ab8
COPY --from=redroid /system/framework/framework-res.apk /in/
RUN set -eux; \
    mkdir /key; \
    for f in platform.pk8 platform.x509.pem; do \
      curl -fsSL "https://android.googlesource.com/platform/build/+/refs/tags/$AOSP_BUILD_TAG/target/product/security/$f?format=TEXT" | base64 -d > "/key/$f"; \
    done; \
    printf '%s  /key/platform.pk8\n%s  /key/platform.x509.pem\n' "$PLATFORM_PK8_SHA256" "$PLATFORM_CERT_SHA256" | sha256sum -c -; \
    apksigner verify --print-certs /in/framework-res.apk | grep -q "Signer #1 certificate SHA-256 digest: $PLATFORM_CERT_DIGEST"
COPY apps/device/ /w/app/
COPY apps/build.sh /w/
RUN set -eux; mkdir /w/test-classes; \
    javac --release 11 -encoding UTF-8 -d /w/test-classes /w/app/src/app/popcan/device/Splits.java /w/app/src/app/popcan/device/Pointers.java /w/app/src/app/popcan/device/Pcm.java /w/app/src/app/popcan/device/Levels.java /w/app/src/app/popcan/device/NetChoice.java /w/app/src/app/popcan/device/FrameSize.java /w/app/src/app/popcan/device/Grants.java \
      /w/app/src/app/popcan/device/Occlusion.java \
      /w/app/test/app/popcan/device/SplitsTest.java /w/app/test/app/popcan/device/PointersTest.java /w/app/test/app/popcan/device/PcmTest.java \
      /w/app/test/app/popcan/device/LevelsTest.java /w/app/test/app/popcan/device/NetChoiceTest.java /w/app/test/app/popcan/device/FrameSizeTest.java \
      /w/app/test/app/popcan/device/GrantsTest.java /w/app/test/app/popcan/device/OcclusionTest.java; \
    java -cp /w/test-classes app.popcan.device.SplitsTest; \
    java -cp /w/test-classes app.popcan.device.PointersTest; \
    java -cp /w/test-classes app.popcan.device.PcmTest; \
    java -cp /w/test-classes app.popcan.device.LevelsTest; \
    java -cp /w/test-classes app.popcan.device.NetChoiceTest; \
    java -cp /w/test-classes app.popcan.device.FrameSizeTest; \
    java -cp /w/test-classes app.popcan.device.GrantsTest; \
    java -cp /w/test-classes app.popcan.device.OcclusionTest; \
    rm -rf /w/test-classes
RUN KEY=/key/platform.pk8 CERT=/key/platform.x509.pem sh /w/build.sh /w/app device; \
    [ "$(aapt2 dump packagename /out/device.apk)" = app.popcan.device ]; \
    apksigner verify --print-certs /out/device.apk | grep -q "Signer #1 certificate SHA-256 digest: $PLATFORM_CERT_DIGEST"

FROM sdk AS signatures-build
ARG DEXLIB2_VERSION=3.0.9
ARG DEXLIB2_SHA256=8b547506f62f91d74b70f4beb4989b99e1ff61fc50b2525e9796ca35f0a351dc
ARG GUAVA_VERSION=31.1-android
ARG GUAVA_SHA256=32ac2ed709d96d278b5d2e3e5cea178fa4939939c525fb647532f013308db309
COPY --from=redroid /system/framework/services.jar /in/
COPY build/signatures/ /w/signatures/
RUN set -eux; \
    mkdir -p /w/signatures/lib; \
    curl -fsSLo /w/signatures/lib/smali-dexlib2.jar "https://dl.google.com/dl/android/maven2/com/android/tools/smali/smali-dexlib2/$DEXLIB2_VERSION/smali-dexlib2-$DEXLIB2_VERSION.jar"; \
    curl -fsSLo /w/signatures/lib/guava.jar "https://repo1.maven.org/maven2/com/google/guava/guava/$GUAVA_VERSION/guava-$GUAVA_VERSION.jar"; \
    printf '%s  /w/signatures/lib/smali-dexlib2.jar\n%s  /w/signatures/lib/guava.jar\n' "$DEXLIB2_SHA256" "$GUAVA_SHA256" | sha256sum -c -; \
    sh /w/signatures/build.sh

FROM sdk AS contacts-build
ARG AOSP_BUILD_TAG=android-16.0.0_r1
ARG SHARED_PK8_SHA256=561dae618ceeb3b97fe92d71c7af8c30b05bfcda661dbb29dcb3883a772c4685
ARG SHARED_CERT_SHA256=d72c27d4375f37c2bc0631a873eb115e030781753846aa2073e0c20e49c45832
ARG SHARED_CERT_DIGEST=28bbfe4a7b97e74681dc55c2fbb6ccb8d6c74963733f6af6ae74d8c3a6e879fd
ARG DEXLIB2_VERSION=3.0.9
ARG DEXLIB2_SHA256=8b547506f62f91d74b70f4beb4989b99e1ff61fc50b2525e9796ca35f0a351dc
ARG GUAVA_VERSION=31.1-android
ARG GUAVA_SHA256=32ac2ed709d96d278b5d2e3e5cea178fa4939939c525fb647532f013308db309
COPY --from=redroid /system/priv-app/ContactsProvider/ContactsProvider.apk /in/
COPY build/contacts/ /w/contacts/
RUN set -eux; \
    mkdir -p /key /w/contacts/lib; \
    for f in shared.pk8 shared.x509.pem; do \
      curl -fsSL "https://android.googlesource.com/platform/build/+/refs/tags/$AOSP_BUILD_TAG/target/product/security/$f?format=TEXT" | base64 -d > "/key/$f"; \
    done; \
    curl -fsSLo /w/contacts/lib/smali-dexlib2.jar "https://dl.google.com/dl/android/maven2/com/android/tools/smali/smali-dexlib2/$DEXLIB2_VERSION/smali-dexlib2-$DEXLIB2_VERSION.jar"; \
    curl -fsSLo /w/contacts/lib/guava.jar "https://repo1.maven.org/maven2/com/google/guava/guava/$GUAVA_VERSION/guava-$GUAVA_VERSION.jar"; \
    printf '%s  /key/shared.pk8\n%s  /key/shared.x509.pem\n%s  /w/contacts/lib/smali-dexlib2.jar\n%s  /w/contacts/lib/guava.jar\n' \
      "$SHARED_PK8_SHA256" "$SHARED_CERT_SHA256" "$DEXLIB2_SHA256" "$GUAVA_SHA256" | sha256sum -c -; \
    SHARED_CERT_DIGEST="$SHARED_CERT_DIGEST" sh /w/contacts/build.sh

FROM sdk AS chromium
ARG TARGETARCH
ARG CHROMIUM_VERSION
ARG CHROMIUM_SHA256_AMD64
ARG CHROMIUM_SHA256_ARM64
ARG WEBVIEW_SHA256_AMD64
ARG WEBVIEW_SHA256_ARM64
COPY build/chromium/fetch.sh /
RUN sh /fetch.sh

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS bluetooth-off-build
COPY --from=redroid /vendor/etc/permissions/handheld_core_hardware.xml /in/
RUN set -eux; \
    mkdir /out; \
    grep -qx '    <feature name="android.hardware.bluetooth" />' /in/handheld_core_hardware.xml; \
    grep -vx '    <feature name="android.hardware.bluetooth" />' /in/handheld_core_hardware.xml > /out/handheld_core_hardware.xml; \
    if grep -q 'android.hardware.bluetooth' /out/handheld_core_hardware.xml; then exit 1; fi

FROM scratch AS bluetooth-off
COPY --from=bluetooth-off-build /out/ /

FROM scratch AS bluetooth-on

FROM bluetooth-on AS bluetooth-auto-amd64
FROM bluetooth-off AS bluetooth-auto-arm64
FROM bluetooth-auto-${TARGETARCH} AS bluetooth-auto

FROM bluetooth-${BLUETOOTH} AS bluetooth

FROM sdk AS emu
ARG TARGETARCH
ARG SYSTEM_IMAGE_ZIP
ARG SYSTEM_IMAGE_SHA256
ARG SYSTEM_IMAGE_ZIP_ARM64
ARG SYSTEM_IMAGE_SHA256_ARM64
ARG NDK_TRANSLATION
COPY build/lpunpack.py /usr/local/bin/lpunpack
WORKDIR /dl
RUN set -eux; \
    case "$TARGETARCH" in \
      amd64) zip="$SYSTEM_IMAGE_ZIP"; sha="$SYSTEM_IMAGE_SHA256"; dir=x86_64 ;; \
      arm64) zip="$SYSTEM_IMAGE_ZIP_ARM64"; sha="$SYSTEM_IMAGE_SHA256_ARM64"; dir=arm64-v8a ;; \
      *) echo "unsupported TARGETARCH: $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    curl -fsSLo sys.zip "https://dl.google.com/android/repository/sys-img/google_apis/$zip"; \
    echo "$sha  sys.zip" | sha256sum -c -; \
    translate=0; [ "$TARGETARCH" != amd64 ] || [ "$NDK_TRANSLATION" != on ] || translate=1; \
    if [ $translate = 1 ]; then unzip -q sys.zip "$dir/system.img" "$dir/vendor.img"; else unzip -q sys.zip "$dir/vendor.img"; fi; \
    rm sys.zip; \
    start=$(sfdisk -d "$dir/vendor.img" | sed -n 's/.*start= *\([0-9]*\).*/\1/p' | head -1); \
    dd if="$dir/vendor.img" of=vendor.ext4 bs=512 skip="$start" status=none; \
    rm "$dir/vendor.img"; \
    mkdir -p /emu/lib64 /emulib /out; \
    for f in bin/hw/android.hardware.wifi-service bin/hw/wpa_supplicant bin/mac80211_create_radios \
      etc/init/android.hardware.wifi-service.rc etc/init/hw/init.ranchu.rc etc/wifi/wpa_supplicant.conf \
      etc/vintf/manifest/android.hardware.wifi-service.xml etc/vintf/manifest/android.hardware.wifi.supplicant.xml \
      etc/vintf/manifest/manifest.xml lib64/libwifi-hal.so; do \
      mkdir -p "/emu/$(dirname $f)"; echo "dump -p /$f /emu/$f"; \
    done > cmds; \
    echo "rdump /lib64 /emulib" >> cmds; \
    debugfs -f cmds vendor.ext4 >/dev/null 2>&1; \
    rm vendor.ext4 cmds; \
    test -f /emu/bin/hw/wpa_supplicant; \
    test -f /emu/lib64/libwifi-hal.so; \
    test -f /emulib/lib64/libwifi-hal.so; \
    : > /ndk_translation.prop; \
    if [ $translate = 1 ]; then \
      lpunpack "$dir/system.img" system system.ext4; \
      rm -r "$dir"; \
      mkdir -p /out/system/lib64 /out/system/bin /out/system/etc; \
      libs=$(debugfs -R 'ls -p /system/lib64' system.ext4 2>/dev/null | awk -F/ '$6 ~ /^lib(ndk_translation|berberis).*\.so$/ {print $6}'); \
      test -n "$libs"; \
      { for l in $libs; do echo "dump -p /system/lib64/$l /out/system/lib64/$l"; done; \
        echo "rdump /system/lib64/arm64 /out/system/lib64"; \
        echo "rdump /system/bin/arm64 /out/system/bin"; \
        echo "dump -p /system/etc/ld.config.arm64.txt /out/system/etc/ld.config.arm64.txt"; \
        echo "cat /system/build.prop"; \
      } > cmds; \
      debugfs -f cmds system.ext4 | { grep '^ro.ndk_translation.version=' || true; } > /ndk_translation.prop; \
      rm system.ext4; \
      test -f /out/system/lib64/libndk_translation.so; \
      test -f /out/system/lib64/arm64/libc.so; \
      test -f /out/system/bin/arm64/linker64; \
    else \
      rm -r "$dir"; \
    fi

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS wifi
RUN apt-get update && apt-get install -y --no-install-recommends binutils && rm -rf /var/lib/apt/lists/*
COPY --from=emu /emu/ /emu/
COPY --from=emu /emulib/lib64/ /emu/lib64/
COPY --from=redroid /vendor/lib64/ /redroid/lib64/
COPY vendor/etc/init/popcan-wifi.rc vendor/bin/popcan-wifi.sh build/wifi/freq-list.sh /in/
RUN set -eux; \
    mkdir -p /out/vendor/lib64; \
    cd /emu; \
    for f in bin/hw/android.hardware.wifi-service bin/hw/wpa_supplicant bin/mac80211_create_radios \
      etc/init/android.hardware.wifi-service.rc etc/wifi/wpa_supplicant.conf \
      etc/vintf/manifest/android.hardware.wifi-service.xml etc/vintf/manifest/android.hardware.wifi.supplicant.xml \
      lib64/libwifi-hal.so; do \
      [ ! -f "$f" ] || { mkdir -p "/out/vendor/$(dirname $f)"; cp "$f" "/out/vendor/$f"; }; \
    done; \
    if [ ! -f etc/vintf/manifest/android.hardware.wifi.supplicant.xml ]; then \
      grep -q '<name>android.hardware.wifi.supplicant</name>' etc/vintf/manifest/manifest.xml; \
      cp etc/vintf/manifest/manifest.xml /out/vendor/etc/vintf/manifest/android.hardware.wifi.supplicant.xml; \
    fi; \
    test -f /out/vendor/bin/hw/android.hardware.wifi-service; \
    added=1; while [ $added = 1 ]; do added=0; \
      for b in $(find /out/vendor -type f \( -path '*/bin/*' -o -name '*.so' \)); do \
        for l in $(readelf -d "$b" | sed -n 's/.*(NEEDED).*\[\(.*\)\]/\1/p'); do \
          [ ! -e "/redroid/lib64/$l" ] && [ ! -e "/out/vendor/lib64/$l" ] && [ -e "lib64/$l" ] || continue; \
          cp "lib64/$l" /out/vendor/lib64/; added=1; \
        done; \
      done; \
    done; \
    mkdir -p /out/vendor/etc/init; \
    { cat /in/popcan-wifi.rc; echo; \
      awk '/^service wpa_supplicant /{p=1} p&&/^$/{exit} p' etc/init/hw/init.ranchu.rc; \
    } > /out/vendor/etc/init/popcan-wifi.rc; \
    grep -q '^service wpa_supplicant /vendor/bin/hw/wpa_supplicant ' /out/vendor/etc/init/popcan-wifi.rc; \
    grep -q 'socket wpa_wlan0' /out/vendor/etc/init/popcan-wifi.rc; \
    sh /in/freq-list.sh /in/popcan-wifi.sh /out/vendor/etc/wifi/wpa_supplicant.conf; \
    chmod 755 /out/vendor/bin/* /out/vendor/bin/hw/*; \
    find /out/vendor -type f ! -path '*/bin/*' -exec chmod 644 {} +

FROM ${ALPINE_IMAGE} AS net
COPY scripts/alpine-sources.sh /usr/local/bin/
RUN set -eux; \
    apk add --no-cache hostapd nftables; \
    mkdir -p /out/lib; \
    for b in /usr/sbin/hostapd /usr/sbin/nft; do \
      cp "$b" /out/; echo "$b" >> /copied; \
      for l in $(ldd "$b" | awk '/=>/ {print $3}'); do cp -L "$l" /out/lib/; echo "$l" >> /copied; done; \
    done; \
    cp -L /lib/ld-musl-*.so.1 /out/lib/ld-musl.so.1; \
    ls /lib/ld-musl-*.so.1 >> /copied; \
    sh /usr/local/bin/alpine-sources.sh /copied /licenses /src/alpine; \
    cp /src/alpine/MANIFEST /licenses/; \
    rm /copied

FROM sdk AS rro
COPY --from=redroid /system/framework/framework-res.apk /system/priv-app/SettingsProvider/SettingsProvider.apk /in/
COPY --from=redroid /system/apex/com.android.tethering* /in/tethering/
COPY build/rro/ /rro/
COPY build/sysconfig/ /sysconfig/
RUN set -eux; \
    aapt2 dump resources /in/framework-res.apk > /w/framework.txt; \
    for r in string/config_ethernet_iface_regex string/config_recentsComponentName string/config_defaultBrowser bool/config_safe_media_volume_enabled bool/config_dreamsSupported xml/config_webview_packages dimen/status_bar_height_default dimen/status_bar_height_portrait dimen/status_bar_height_landscape dimen/display_cutout_touchable_region_size; do \
      grep -qE " $r( |\$)" /w/framework.txt; \
    done; \
    rm /w/framework.txt; \
    sh /rro/overlay.sh /rro/framework.xml PopcanFramework /rro/res; \
    sh /rro/overlay.sh /rro/webview.xml PopcanWebView /rro/webview-res; \
    sh /rro/overlay.sh /rro/wallpaper.xml PopcanWallpaper /rro/wallpaper-res; \
    sh /rro/provisioned.sh; \
    scr=$(find /in/tethering -path '*/priv-app/ServiceConnectivityResources*/*.apk' | head -1); \
    if [ -z "$scr" ] && ls /in/tethering/*.apex >/dev/null 2>&1; then \
      unzip -q /in/tethering/*.apex apex_payload.img; \
      dir=$(debugfs -R 'ls /priv-app' apex_payload.img 2>/dev/null | tr -s ' ' '\n' | grep '^ServiceConnectivityResources' | head -1); \
      debugfs -R "dump /priv-app/$dir/ServiceConnectivityResources.apk scr.apk" apex_payload.img; \
      rm apex_payload.img; scr=scr.apk; \
    fi; \
    aapt2 dump resources "$scr" | grep -q 'string/config_ethernet_iface_regex'; \
    aapt2 dump overlayable "$scr" | grep -q 'name="ServiceConnectivityResourcesConfig"'; \
    sh /rro/overlay.sh /rro/connectivity.xml PopcanNoEthernetConnectivity /rro/res -I "$scr"

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS init
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd ./cmd
COPY proto ./proto
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/popcan-init ./cmd/popcan-init && \
    CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/popcan-net ./cmd/popcan-net
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/popcan-data ./cmd/popcan-data
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/popcan-web ./cmd/popcan-web
COPY NOTICE THIRD-PARTY-GO ./
COPY scripts/go-licenses.sh ./scripts/
RUN sh scripts/go-licenses.sh collect /licenses

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS vendor
ARG TARGETARCH
ARG NDK_TRANSLATION
COPY --from=redroid /vendor/bin/gpu_config.sh /vendor/build.prop /in/
COPY --from=redroid /odm/etc/build.prop /in/odm.prop
COPY --from=redroid /system/build.prop /in/system.prop
COPY --from=emu /ndk_translation.prop /in/
COPY build/boot-props.sh build/abi.sh /
RUN set -eux; \
    mkdir -p /out/vendor/bin /out/odm/etc /out/system; \
    grep -q '^    setprop ro.hardware.gralloc gbm$' /in/gpu_config.sh; \
    sed "s/^    setprop ro.hardware.gralloc gbm\$/    setprop ro.hardware.gralloc cros/" /in/gpu_config.sh > /out/vendor/bin/gpu_config.sh; \
    grep -q "^    setprop ro.hardware.gralloc cros\$" /out/vendor/bin/gpu_config.sh; \
    grep -q '^    setprop ro.hardware.gralloc redroid$' /out/vendor/bin/gpu_config.sh; \
    sed -i "s/^    setprop ro.hardware.gralloc redroid\$/    setprop ro.hardware.gralloc popcan/" /out/vendor/bin/gpu_config.sh; \
    grep -q "^    setprop ro.hardware.gralloc popcan\$" /out/vendor/bin/gpu_config.sh; \
    cp /in/build.prop /out/vendor/build.prop; cp /in/odm.prop /out/odm/etc/build.prop; cp /in/system.prop /out/system/build.prop; \
    sh /abi.sh "$TARGETARCH" "$NDK_TRANSLATION" /in/ndk_translation.prop /out/vendor/build.prop /out/odm/etc/build.prop /out/system/build.prop; \
    grep -qx 'ro.boot.use_redroid_c2=1' /out/vendor/build.prop; \
    echo 'service.adb.root=1' >> /out/vendor/build.prop; \
    echo 'ro.adb.secure=1' >> /out/vendor/build.prop; \
    printf 'ro.logd.kernel=false\nro.logd.auditd=false\nro.camera.enableLazyHal=true\n' >> /out/vendor/build.prop; \
    sh /boot-props.sh /out/vendor/build.prop /in/system.prop

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS rc
COPY --from=redroid /system/etc/init/hw/init.rc /vendor/etc/init/redroid.common.rc /in/
RUN set -eux; \
    mkdir -p /out; \
    grep -q '^    write /proc/sys/kernel/sysrq 0$' /in/init.rc; \
    grep -q '^    write /proc/sys/kernel/modprobe' /in/init.rc; \
    grep -q '^    write /proc/sys/vm/mmap_min_addr 32768$' /in/init.rc; \
    grep -q '^    write /proc/sys/kernel/pid_max' /in/redroid.common.rc; \
    for f in init.rc redroid.common.rc; do \
      sed -E '/^\s*write \/proc\/sys\/(kernel|vm|fs|abi|debug|dev|user)\//d' "/in/$f" > "/out/$f"; \
      ! grep -E 'write /proc/sys/' "/out/$f" | grep -v '/proc/sys/net/'; \
    done

FROM scratch AS licenses
COPY --from=init /licenses/ /go/
COPY --from=net /licenses/ /alpine/
COPY --from=vulkan-licenses / /

FROM redroid AS assembled
COPY --from=emu /out/ /
COPY --from=rc --chown=0:0 --chmod=644 /out/init.rc /system/etc/init/hw/init.rc
COPY --from=rc --chown=0:0 --chmod=644 /out/redroid.common.rc /vendor/etc/init/redroid.common.rc
COPY --from=vendor --chown=0:2000 --chmod=755 /out/vendor/bin/gpu_config.sh /vendor/bin/gpu_config.sh
COPY --from=vendor --chown=0:0 --chmod=600 /out/vendor/build.prop /vendor/build.prop
COPY --from=vendor --chown=0:0 --chmod=600 /out/odm/etc/build.prop /odm/etc/build.prop
COPY --from=vendor --chown=0:0 --chmod=600 /out/system/build.prop /system/build.prop
COPY --chown=0:2000 --chmod=755 vendor/bin/redroid.c2.sh vendor/bin/popcan-cacerts.sh vendor/bin/popcan-signatures.sh vendor/bin/popcan-contacts.sh /vendor/bin/
COPY --chown=0:0 --chmod=644 vendor/etc/init/popcan-c2.rc vendor/etc/init/popcan-device.rc vendor/etc/init/popcan-cacerts.rc vendor/etc/init/popcan-net.rc vendor/etc/init/popcan-signatures.rc vendor/etc/init/popcan-contacts.rc /vendor/etc/init/
COPY --from=chromium --chown=0:0 --chmod=644 /out/webview.apk /system/product/app/webview/webview.apk
COPY --from=chromium --chown=0:0 --chmod=644 /out/chromium.apk /system/product/app/Chromium/Chromium.apk
COPY --from=apps-build --chown=0:0 --chmod=644 /out/device.apk /system/priv-app/PopcanDevice/PopcanDevice.apk
COPY --from=signatures-build --chown=0:0 /out/ /system/framework/popcan/
COPY --from=contacts-build --chown=0:0 --chmod=644 /out/ContactsProvider.apk /system/priv-app/ContactsProvider/ContactsProvider.apk
COPY --chown=0:0 --chmod=644 build/permissions/privapp-permissions-popcan.xml /system/etc/permissions/
COPY --chown=0:0 --chmod=644 build/permissions/default-permissions-popcan.xml /system/etc/default-permissions/
COPY --chown=0:0 --chmod=644 build/sysconfig/popcan-device.xml build/sysconfig/popcan-hidden-components.xml /system/etc/sysconfig/
COPY --from=biometrics-build --chown=0:2000 --chmod=755 /out/bin/hw/ /vendor/bin/hw/
COPY --chown=0:0 --chmod=644 build/biometrics/android.hardware.biometrics-popcan.rc /vendor/etc/init/
COPY --chown=0:0 --chmod=644 build/biometrics/android.hardware.biometrics-popcan.xml /vendor/etc/vintf/manifest/
COPY --chown=0:0 --chmod=644 build/biometrics/android.hardware.biometrics.xml /vendor/etc/permissions/
COPY --from=sensors-build --chown=0:2000 --chmod=755 /out/bin/hw/ /vendor/bin/hw/
COPY --chown=0:0 --chmod=644 build/sensors/android.hardware.sensors-popcan.rc /vendor/etc/init/
COPY --chown=0:0 --chmod=644 build/sensors/android.hardware.sensors-popcan.xml /vendor/etc/vintf/manifest/
COPY --chown=0:0 --chmod=644 build/sensors/android.hardware.sensors.xml /vendor/etc/permissions/
COPY --from=vulkan --chown=0:0 --chmod=644 / /vendor/lib64/hw/
COPY --from=bluetooth --chown=0:0 --chmod=644 / /vendor/etc/permissions/
COPY --from=camera --chown=0:0 / /vendor/
COPY --from=gralloc --chown=0:0 / /vendor/
COPY --from=nfc --chown=0:0 / /vendor/
COPY --from=wifi --chown=0:0 /out/vendor/ /vendor/
COPY --chown=0:2000 --chmod=755 vendor/bin/popcan-wifi.sh /vendor/bin/popcan-wifi.sh
COPY --from=net --chown=0:0 /out/ /vendor/popcan-net/
COPY --from=rro --chown=0:0 /out/system/ /system/
COPY --from=init /out/popcan-init /popcan-init
COPY --from=init --chown=0:0 --chmod=700 /out/popcan-net /vendor/bin/popcan-net
COPY --from=init --chown=0:0 --chmod=755 /out/popcan-data /vendor/bin/popcan-data
COPY --chown=0:0 --chmod=644 vendor/etc/init/popcan-data.rc /vendor/etc/init/
COPY --from=init --chown=0:2000 --chmod=750 /out/popcan-web /vendor/bin/popcan-web
COPY --chown=0:0 --chmod=644 vendor/etc/init/popcan-web.rc /vendor/etc/init/
COPY --chown=0:0 --chmod=644 NOTICE LICENSE /system/etc/popcan/
COPY --chown=0:0 LICENSES/ /system/etc/popcan/LICENSES/
COPY --from=licenses --chown=0:0 / /system/etc/popcan/licenses/

FROM sdk AS kernel-compat-build
ARG TARGETARCH
COPY build/kernel-compat/uname.c build/kernel-compat/ashmem.c build/kernel-compat/build.sh /w/
RUN sh /w/build.sh

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS kernel-compat-rc
COPY --from=assembled /system/etc/init/ /in/system/etc/init/
COPY --from=assembled /system/system_ext/etc/init/ /in/system/system_ext/etc/init/
COPY --from=assembled /vendor/etc/init/ /in/vendor/etc/init/
COPY build/kernel-compat/popcan-netbpfload.rc build/kernel-compat/popcan-ashmem.rc /in/system/etc/init/
COPY build/kernel-compat/patch-rc.sh /
RUN sh /patch-rc.sh

FROM assembled AS compat
COPY --from=kernel-compat-build --chown=0:0 /out/ /
COPY --from=kernel-compat-rc --chown=0:0 /in/ /
COPY --chown=0:0 build/kernel-compat/popcan-netbpfload.sh /system/bin/

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS caps
COPY --from=compat /system/etc/init/ /in/system/etc/init/
COPY --from=compat /vendor/etc/init/ /in/vendor/etc/init/
COPY build/caps/strip-caps.sh /
RUN mkdir /out && sh /strip-caps.sh

FROM compat AS capped
COPY --from=caps --chown=0:0 /out/ /

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS netd
COPY --from=capped /system/bin/ /bin-in/
COPY build/netd/ /netd/
RUN sh /netd/install.sh

FROM sdk AS servicemanager-build
ARG TARGETARCH
COPY build/servicemanager/selinux.c build/servicemanager/build.sh /w/
RUN sh /w/build.sh

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS servicemanager-rc
COPY --from=capped /system/etc/init/ /in/system/etc/init/
COPY --from=capped /system/bin/servicemanager /in/
COPY build/servicemanager/patch-rc.sh /
RUN sh /patch-rc.sh

FROM capped AS full
COPY --from=netd --chown=0:2000 /out/system/bin/ /system/bin/
COPY --from=servicemanager-build --chown=0:0 /out/system/lib64/ /system/lib64/
COPY --from=servicemanager-rc --chown=0:0 /out/system/etc/init/ /system/etc/init/

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS prune
RUN apt-get update && apt-get install -y --no-install-recommends libcap2-bin && rm -rf /var/lib/apt/lists/*
COPY --from=full / /rootfs/
COPY build/prune/prune.sh /
RUN --mount=type=bind,from=full,target=/full set -eux; \
    sh /prune.sh /rootfs; \
    (cd /full && getcap -r . 2>/dev/null | sort) > /caps.full; \
    (cd /rootfs && getcap -r . 2>/dev/null | sort) > /caps.pruned; \
    diff /caps.full /caps.pruned; \
    rm /caps.full /caps.pruned

FROM sdk AS probe-build
COPY apps/probe/ /w/app/
COPY apps/build.sh /w/
RUN sh /w/build.sh /w/app probe

FROM scratch AS probe
COPY --from=probe-build /out/probe.apk /

FROM sdk AS fixtures-build
COPY apps/fixtures/build.sh /w/
RUN sh /w/build.sh

FROM scratch AS fixtures
COPY --from=fixtures-build /out/ /

FROM scratch AS source
COPY --from=net /src/ /
COPY NOTICE LICENSE /
COPY LICENSES/ /LICENSES/
COPY docs/SOURCE.md /README.md

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS version
ARG POPCAN_VERSION=dev
RUN set -eu; mkdir /out; printf '%s\n' "$POPCAN_VERSION" | grep -qxE '[A-Za-z0-9._+-]{1,64}'; printf '%s\n' "$POPCAN_VERSION" > /out/version

FROM scratch
COPY --from=prune /rootfs/ /
COPY --from=version --chown=0:0 --chmod=644 /out/version /system/etc/popcan/version
ENTRYPOINT ["/popcan-init"]
CMD ["qemu=1", "androidboot.hardware=redroid", "androidboot.redroid_gpu_mode=guest", "androidboot.use_memfd=true"]

