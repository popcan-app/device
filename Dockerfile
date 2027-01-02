# Popcan's Android 16 image: redroid's 64-bit-only base with software video
# encoders, an unprivileged init wrapper, a simulated Wi-Fi, the Popcan system
# app (home, recents, keyboard, control socket), fake fingerprint and face
# HALs, Chromium as the browser and WebView, and the
# system apps Popcan doesn't use removed. What it embeds is pinned in
# versions/16.yaml (cmd/pins turns it into build arguments); linux/amd64 and
# linux/arm64.

ARG REDROID_IMAGE=docker.io/redroid/redroid:16.0.0_64only-latest@sha256:7b1e389bd15f37af3bcd06138f5b2ffa7cfba4332bd5ef54c53e99c2f160a15b
ARG BLUETOOTH=auto
ARG CAMERA=on
ARG NFC=on
ARG NDK_TRANSLATION=off
ARG GO_IMAGE=docker.io/library/golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f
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
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo ndk.zip "https://dl.google.com/android/repository/android-ndk-$NDK-linux.zip"; \
    echo "$NDK_SHA256  ndk.zip" | sha256sum -c -; \
    unzip -q ndk.zip; mv "android-ndk-$NDK" ndk; rm ndk.zip; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo bt.zip "https://dl.google.com/android/repository/$BUILD_TOOLS_ZIP"; \
    echo "$BUILD_TOOLS_SHA256  bt.zip" | sha256sum -c -; \
    unzip -q bt.zip; mv android-15 build-tools; rm bt.zip; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo platform.zip "https://dl.google.com/android/repository/$PLATFORM_ZIP"; \
    echo "$PLATFORM_SHA256  platform.zip" | sha256sum -c -; \
    unzip -q platform.zip 'android-36/android.jar'; mv android-36 platform; rm platform.zip; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo aapt2.jar "https://dl.google.com/android/maven2/com/android/tools/build/aapt2/$AAPT2_VERSION/aapt2-$AAPT2_VERSION-linux.jar"; \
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

FROM aosp AS camera-build
ARG TARGETARCH
ARG STB_COMMIT=003501f6d7a8668ce8b6d875e34dd97ad0d5d5b5
ARG STB_SHA256=cbd5f0ad7a9cf4468affb36354a1d2338034f2c12473cf1a8e32053cb6914a05
RUN set -eux; \
    mkdir -p src; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo src/stb_image_write.h "https://raw.githubusercontent.com/nothings/stb/$STB_COMMIT/stb_image_write.h"; \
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

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS hwcomposer-test
RUN apt-get update && apt-get install -y --no-install-recommends gcc libc6-dev && rm -rf /var/lib/apt/lists/*
COPY build/hwcomposer/rate.h build/hwcomposer/rate_test.c /src/
RUN gcc -std=c11 -O2 -Wall -Wextra -Werror -o /rate-test /src/rate_test.c && /rate-test > /passed

FROM sdk AS hwcomposer-build
ARG TARGETARCH
COPY --from=hwcomposer-test /passed /w/hwcomposer-test-passed
COPY build/hwcomposer/hwcomposer.c build/hwcomposer/rate.h build/hwcomposer/build.sh /w/
RUN sh /w/build.sh

FROM scratch AS hwcomposer
COPY --from=hwcomposer-build /out/ /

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
      curl --retry 5 --retry-delay 5 --retry-all-errors -fsSL "https://android.googlesource.com/platform/build/+/refs/tags/$AOSP_BUILD_TAG/target/product/security/$f?format=TEXT" | base64 -d > "/key/$f"; \
    done; \
    printf '%s  /key/platform.pk8\n%s  /key/platform.x509.pem\n' "$PLATFORM_PK8_SHA256" "$PLATFORM_CERT_SHA256" | sha256sum -c -; \
    apksigner verify --print-certs /in/framework-res.apk | grep -q "Signer #1 certificate SHA-256 digest: $PLATFORM_CERT_DIGEST"
COPY apps/device/ /w/app/
COPY apps/printspooler/ /w/printspooler/
COPY apps/device/res-translations/ /w/printspooler/res-translations/
COPY apps/build.sh /w/
RUN set -eux; mkdir /w/test-classes; \
    javac --release 11 -encoding UTF-8 -d /w/test-classes /w/app/src/app/popcan/device/Splits.java /w/app/src/app/popcan/device/LockedAgain.java /w/app/src/app/popcan/device/Pointers.java /w/app/src/app/popcan/device/Pcm.java /w/app/src/app/popcan/device/Levels.java /w/app/src/app/popcan/device/NetChoice.java /w/app/src/app/popcan/device/FrameSize.java /w/app/src/app/popcan/device/Grants.java \
      /w/app/src/app/popcan/device/Occlusion.java /w/app/src/app/popcan/device/ServicesWord.java \
      /w/app/src/app/popcan/device/StoreJson.java /w/app/src/app/popcan/device/StoreReply.java /w/app/src/app/popcan/device/StoreSigners.java \
      /w/app/src/app/popcan/device/StoreJobs.java /w/app/src/app/popcan/device/TrustedChromium.java \
      /w/app/src/app/popcan/device/AutofillIdentity.java /w/app/src/app/popcan/device/AutofillFields.java \
      /w/app/src/app/popcan/device/AutofillEntries.java /w/app/src/app/popcan/device/AutofillPending.java /w/app/src/app/popcan/device/AutofillTargets.java /w/app/src/app/popcan/device/AutofillSaves.java /w/app/src/app/popcan/device/AutofillWords.java /w/app/src/app/popcan/device/PasskeyAsker.java \
      /w/app/src/app/popcan/device/UiIds.java /w/app/src/app/popcan/device/UiDiff.java \
      /w/app/src/app/popcan/device/InputTypes.java /w/app/src/app/popcan/device/ReachPolicy.java /w/app/src/app/popcan/device/UiLease.java /w/app/src/app/popcan/device/StreamCount.java /w/app/src/app/popcan/device/ActiveDisplays.java /w/app/src/app/popcan/device/SessionNames.java /w/app/src/app/popcan/device/StillKeyframe.java /w/app/src/app/popcan/device/ScreenFrames.java /w/app/src/app/popcan/device/FirstTouch.java /w/app/src/app/popcan/device/Lane.java /w/app/src/app/popcan/device/EmptyPage.java /w/app/src/app/popcan/device/CacheAge.java /w/app/src/app/popcan/device/WaitLimit.java /w/app/src/app/popcan/device/Scrolls.java /w/app/src/app/popcan/device/PlatformApps.java /w/app/src/app/popcan/device/PlatformClose.java /w/app/src/app/popcan/device/AgentPolicy.java /w/app/src/app/popcan/device/Overwrite.java /w/app/src/app/popcan/device/CalendarPage.java /w/app/src/app/popcan/device/BrowserWindows.java /w/app/src/app/popcan/device/SavedFiles.java /w/app/src/app/popcan/device/PrintTouch.java /w/app/src/app/popcan/device/StartVerdict.java \
      /w/app/test/app/popcan/device/SplitsTest.java /w/app/test/app/popcan/device/PointersTest.java /w/app/test/app/popcan/device/PcmTest.java \
      /w/app/test/app/popcan/device/LevelsTest.java /w/app/test/app/popcan/device/NetChoiceTest.java /w/app/test/app/popcan/device/FrameSizeTest.java \
      /w/app/test/app/popcan/device/GrantsTest.java /w/app/test/app/popcan/device/OcclusionTest.java \
      /w/app/test/app/popcan/device/ServicesWordTest.java /w/app/test/app/popcan/device/StoreReplyTest.java \
      /w/app/test/app/popcan/device/StoreReplyFuzz.java /w/app/test/app/popcan/device/StoreSignersTest.java \
      /w/app/test/app/popcan/device/StoreJobsTest.java /w/app/test/app/popcan/device/TrustedChromiumTest.java \
      /w/app/test/app/popcan/device/AutofillIdentityTest.java /w/app/test/app/popcan/device/AutofillFieldsTest.java \
      /w/app/test/app/popcan/device/AutofillEntriesTest.java /w/app/test/app/popcan/device/AutofillPendingTest.java /w/app/test/app/popcan/device/AutofillTargetsTest.java /w/app/test/app/popcan/device/AutofillFormsTest.java /w/app/test/app/popcan/device/AutofillSavesTest.java /w/app/test/app/popcan/device/PasskeyAskerTest.java \
      /w/app/test/app/popcan/device/AutofillEntriesFuzz.java \
      /w/app/test/app/popcan/device/UiDiffTest.java /w/app/test/app/popcan/device/ReachPolicyTest.java /w/app/test/app/popcan/device/UiLeaseTest.java \
      /w/app/test/app/popcan/device/StreamCountTest.java /w/app/test/app/popcan/device/ActiveDisplaysTest.java /w/app/test/app/popcan/device/SessionNamesTest.java /w/app/test/app/popcan/device/StillKeyframeTest.java /w/app/test/app/popcan/device/ScreenFramesTest.java \
      /w/app/test/app/popcan/device/FirstTouchTest.java /w/app/test/app/popcan/device/LaneTest.java \
      /w/app/test/app/popcan/device/EmptyPageTest.java /w/app/test/app/popcan/device/CacheAgeTest.java /w/app/test/app/popcan/device/WaitLimitTest.java /w/app/test/app/popcan/device/ScrollsTest.java \
      /w/app/test/app/popcan/device/PlatformAppsTest.java /w/app/test/app/popcan/device/PlatformCloseTest.java /w/app/test/app/popcan/device/AgentPolicyTest.java \
      /w/app/test/app/popcan/device/OverwriteTest.java /w/app/test/app/popcan/device/LockedAgainTest.java /w/app/test/app/popcan/device/CalendarPageTest.java /w/app/test/app/popcan/device/BrowserWindowsTest.java /w/app/test/app/popcan/device/SavedFilesTest.java /w/app/test/app/popcan/device/PrintTouchTest.java /w/app/test/app/popcan/device/StartVerdictTest.java; \
    java -cp /w/test-classes app.popcan.device.SplitsTest; \
    java -cp /w/test-classes app.popcan.device.PointersTest; \
    java -cp /w/test-classes app.popcan.device.PcmTest; \
    java -cp /w/test-classes app.popcan.device.LevelsTest; \
    java -cp /w/test-classes app.popcan.device.NetChoiceTest; \
    java -cp /w/test-classes app.popcan.device.FrameSizeTest; \
    java -cp /w/test-classes app.popcan.device.GrantsTest; \
    java -cp /w/test-classes app.popcan.device.OcclusionTest; \
    java -cp /w/test-classes app.popcan.device.ServicesWordTest; \
    java -cp /w/test-classes app.popcan.device.StoreReplyTest; \
    java -cp /w/test-classes app.popcan.device.StoreReplyFuzz 100000; \
    java -cp /w/test-classes app.popcan.device.StoreSignersTest; \
    java -cp /w/test-classes app.popcan.device.StoreJobsTest; \
    java -cp /w/test-classes app.popcan.device.TrustedChromiumTest; \
    java -cp /w/test-classes app.popcan.device.AutofillIdentityTest; \
    java -cp /w/test-classes app.popcan.device.AutofillFieldsTest; \
    java -cp /w/test-classes app.popcan.device.AutofillEntriesTest; \
    java -cp /w/test-classes app.popcan.device.AutofillPendingTest; \
    java -cp /w/test-classes app.popcan.device.AutofillTargetsTest; \
    java -cp /w/test-classes app.popcan.device.AutofillFormsTest; \
    java -cp /w/test-classes app.popcan.device.AutofillSavesTest; \
    java -cp /w/test-classes app.popcan.device.PasskeyAskerTest; \
    java -cp /w/test-classes app.popcan.device.AutofillEntriesFuzz 20000; \
    java -cp /w/test-classes app.popcan.device.UiDiffTest; \
    java -cp /w/test-classes app.popcan.device.ReachPolicyTest; \
    java -cp /w/test-classes app.popcan.device.UiLeaseTest; \
    java -cp /w/test-classes app.popcan.device.StreamCountTest; \
    java -cp /w/test-classes app.popcan.device.ActiveDisplaysTest; \
    java -cp /w/test-classes app.popcan.device.SessionNamesTest; \
    java -cp /w/test-classes app.popcan.device.StillKeyframeTest; \
    java -cp /w/test-classes app.popcan.device.ScreenFramesTest; \
    java -cp /w/test-classes app.popcan.device.FirstTouchTest; \
    java -cp /w/test-classes app.popcan.device.LaneTest; \
    java -cp /w/test-classes app.popcan.device.EmptyPageTest; \
    java -cp /w/test-classes app.popcan.device.CacheAgeTest; \
    java -cp /w/test-classes app.popcan.device.WaitLimitTest; \
    java -cp /w/test-classes app.popcan.device.ScrollsTest; \
    java -cp /w/test-classes app.popcan.device.PlatformAppsTest; \
    java -cp /w/test-classes app.popcan.device.PlatformCloseTest; \
    java -cp /w/test-classes app.popcan.device.AgentPolicyTest; \
    java -cp /w/test-classes app.popcan.device.OverwriteTest; \
    java -cp /w/test-classes app.popcan.device.LockedAgainTest; \
    java -cp /w/test-classes app.popcan.device.CalendarPageTest; \
    java -cp /w/test-classes app.popcan.device.BrowserWindowsTest; \
    java -cp /w/test-classes app.popcan.device.SavedFilesTest; \
    java -cp /w/test-classes app.popcan.device.StartVerdictTest; \
    java -cp /w/test-classes app.popcan.device.PrintTouchTest; \
    javac --release 11 -encoding UTF-8 -d /w/test-classes /w/printspooler/src/com/android/printspooler/Paper.java /w/printspooler/src/com/android/printspooler/Turns.java /w/printspooler/test/com/android/printspooler/PaperTest.java /w/printspooler/test/com/android/printspooler/TurnsTest.java; \
    java -cp /w/test-classes com.android.printspooler.PaperTest; \
    java -cp /w/test-classes com.android.printspooler.TurnsTest; \
    rm -rf /w/test-classes
RUN KEY=/key/platform.pk8 CERT=/key/platform.x509.pem sh /w/build.sh /w/app device; \
    KEY=/key/platform.pk8 CERT=/key/platform.x509.pem sh /w/build.sh /w/printspooler printspooler; \
    [ "$(aapt2 dump packagename /out/device.apk)" = app.popcan.device ]; \
    [ "$(aapt2 dump packagename /out/printspooler.apk)" = com.android.printspooler ]; \
    apksigner verify --print-certs /out/device.apk | grep -q "Signer #1 certificate SHA-256 digest: $PLATFORM_CERT_DIGEST"

FROM sdk AS services-build
ARG DEXLIB2_VERSION=3.0.9
ARG DEXLIB2_SHA256=8b547506f62f91d74b70f4beb4989b99e1ff61fc50b2525e9796ca35f0a351dc
ARG GUAVA_VERSION=31.1-android
ARG GUAVA_SHA256=32ac2ed709d96d278b5d2e3e5cea178fa4939939c525fb647532f013308db309
COPY --from=redroid /system/framework/services.jar /system/framework/framework.jar /in/
COPY --from=redroid /system/apex/com.android.bt* /in/bt/
COPY build/services/ /w/services/
RUN set -eux; \
    mkdir -p /w/services/lib; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo /w/services/lib/smali-dexlib2.jar "https://dl.google.com/dl/android/maven2/com/android/tools/smali/smali-dexlib2/$DEXLIB2_VERSION/smali-dexlib2-$DEXLIB2_VERSION.jar"; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo /w/services/lib/guava.jar "https://repo1.maven.org/maven2/com/google/guava/guava/$GUAVA_VERSION/guava-$GUAVA_VERSION.jar"; \
    printf '%s  /w/services/lib/smali-dexlib2.jar\n%s  /w/services/lib/guava.jar\n' "$DEXLIB2_SHA256" "$GUAVA_SHA256" | sha256sum -c -; \
    sh /w/services/build.sh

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
      curl --retry 5 --retry-delay 5 --retry-all-errors -fsSL "https://android.googlesource.com/platform/build/+/refs/tags/$AOSP_BUILD_TAG/target/product/security/$f?format=TEXT" | base64 -d > "/key/$f"; \
    done; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo /w/contacts/lib/smali-dexlib2.jar "https://dl.google.com/dl/android/maven2/com/android/tools/smali/smali-dexlib2/$DEXLIB2_VERSION/smali-dexlib2-$DEXLIB2_VERSION.jar"; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo /w/contacts/lib/guava.jar "https://repo1.maven.org/maven2/com/google/guava/guava/$GUAVA_VERSION/guava-$GUAVA_VERSION.jar"; \
    printf '%s  /key/shared.pk8\n%s  /key/shared.x509.pem\n%s  /w/contacts/lib/smali-dexlib2.jar\n%s  /w/contacts/lib/guava.jar\n' \
      "$SHARED_PK8_SHA256" "$SHARED_CERT_SHA256" "$DEXLIB2_SHA256" "$GUAVA_SHA256" | sha256sum -c -; \
    SHARED_CERT_DIGEST="$SHARED_CERT_DIGEST" sh /w/contacts/build.sh

FROM sdk AS downloads-build
ARG AOSP_BUILD_TAG=android-16.0.0_r1
ARG MEDIA_PK8_SHA256=ab578e1fcc9297cc33202dd1806bd33575c405a5daba34d096da7d7fe30752fc
ARG MEDIA_CERT_SHA256=84c279d163d2ff27b63d1b63bb648bc413216f4a97bf716023d1fe480020dddc
ARG MEDIA_CERT_DIGEST=465983f7791f2abeb43ea2cbdc7f21a8260b72bc08a55c839fc1a43bc741a81e
ARG DEXLIB2_VERSION=3.0.9
ARG DEXLIB2_SHA256=8b547506f62f91d74b70f4beb4989b99e1ff61fc50b2525e9796ca35f0a351dc
ARG GUAVA_VERSION=31.1-android
ARG GUAVA_SHA256=32ac2ed709d96d278b5d2e3e5cea178fa4939939c525fb647532f013308db309
COPY --from=redroid /system/priv-app/DownloadProvider/DownloadProvider.apk /in/
COPY build/downloads/ /w/downloads/
RUN set -eux; \
    mkdir -p /key /w/downloads/lib; \
    for f in media.pk8 media.x509.pem; do \
      curl --retry 5 --retry-delay 5 --retry-all-errors -fsSL "https://android.googlesource.com/platform/build/+/refs/tags/$AOSP_BUILD_TAG/target/product/security/$f?format=TEXT" | base64 -d > "/key/$f"; \
    done; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo /w/downloads/lib/smali-dexlib2.jar "https://dl.google.com/dl/android/maven2/com/android/tools/smali/smali-dexlib2/$DEXLIB2_VERSION/smali-dexlib2-$DEXLIB2_VERSION.jar"; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo /w/downloads/lib/guava.jar "https://repo1.maven.org/maven2/com/google/guava/guava/$GUAVA_VERSION/guava-$GUAVA_VERSION.jar"; \
    printf '%s  /key/media.pk8\n%s  /key/media.x509.pem\n%s  /w/downloads/lib/smali-dexlib2.jar\n%s  /w/downloads/lib/guava.jar\n' \
      "$MEDIA_PK8_SHA256" "$MEDIA_CERT_SHA256" "$DEXLIB2_SHA256" "$GUAVA_SHA256" | sha256sum -c -; \
    MEDIA_CERT_DIGEST="$MEDIA_CERT_DIGEST" sh /w/downloads/build.sh

FROM sdk AS chromium
ARG TARGETARCH
ARG CHROMIUM_RELEASE
ARG CHROMIUM_VERSION
ARG CHROMIUM_SHA256_AMD64
ARG CHROMIUM_SHA256_ARM64
ARG WEBVIEW_SHA256_AMD64
ARG WEBVIEW_SHA256_ARM64
COPY build/chromium/fetch.sh /
RUN sh /fetch.sh
COPY build/chromium/policies.sh build/services/src/com/android/server/pm/PopcanBrowser.java /
RUN sh /policies.sh /out/chromium.apk /PopcanBrowser.java

FROM sdk AS microg
ARG TARGETARCH
ARG SERVICES_VERSION
ARG SERVICES_CERT_SHA256
ARG GMS_SHA256_AMD64
ARG GMS_SHA256_ARM64
ARG VENDING_SHA256_AMD64
ARG VENDING_SHA256_ARM64
COPY build/play/fetch.sh build/play/microg.sh /
RUN sh /microg.sh

FROM sdk AS store
ARG STORE_VERSION
ARG STORE_CERT_SHA256
ARG STORE_SHA256
COPY build/play/fetch.sh /
RUN sh /fetch.sh "https://github.com/popcan-app/store/releases/download/v$STORE_VERSION/popcan-store-$STORE_VERSION.apk" \
      "$STORE_SHA256" app.popcan.store "$STORE_CERT_SHA256" none /out/PopcanStore.apk

FROM sdk AS privapp
COPY --from=redroid /system/framework/framework-res.apk /in/
COPY --from=apps-build /out/device.apk /in/
COPY --from=microg /out/ /in/
COPY --from=store /out/ /in/
COPY build/permissions/ /permissions/
RUN set -eux; \
    aapt2 dump xmltree --file AndroidManifest.xml /in/framework-res.apk > /w/framework.txt; \
    for a in device GmsCore FakeStore PopcanStore; do aapt2 dump permissions "/in/$a.apk" > "/w/$a.txt"; done; \
    python3 -I /permissions/check.py /w/framework.txt /permissions/privapp-permissions-popcan.xml app.popcan.device /w/device.txt; \
    python3 -I /permissions/check.py /w/framework.txt /permissions/privapp-permissions-popcan-services.xml \
      com.google.android.gms /w/GmsCore.txt com.android.vending /w/FakeStore.txt app.popcan.store /w/PopcanStore.txt; \
    mkdir /out; cp /permissions/privapp-permissions-*.xml /out/

FROM sdk AS store-source
ARG STORE_VERSION
ARG STORE_SOURCE_SHA256
RUN set -eux; \
    mkdir /out; f="/out/popcan-store-$STORE_VERSION-source.tar.gz"; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo "$f" "https://github.com/popcan-app/store/releases/download/v$STORE_VERSION/${f##*/}"; \
    echo "$STORE_SOURCE_SHA256  $f" | sha256sum -c -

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
COPY build/permissions/android.hardware.bluetooth_le.xml /

FROM bluetooth-on AS bluetooth-auto-amd64
FROM bluetooth-on AS bluetooth-auto-arm64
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
    mkdir -p /out; \
    : > /ndk_translation.prop; \
    translate=0; [ "$TARGETARCH" != amd64 ] || [ "$NDK_TRANSLATION" != on ] || translate=1; \
    if [ $translate = 1 ]; then \
      case "$TARGETARCH" in \
        amd64) zip="$SYSTEM_IMAGE_ZIP"; sha="$SYSTEM_IMAGE_SHA256"; dir=x86_64 ;; \
        arm64) zip="$SYSTEM_IMAGE_ZIP_ARM64"; sha="$SYSTEM_IMAGE_SHA256_ARM64"; dir=arm64-v8a ;; \
        *) echo "unsupported TARGETARCH: $TARGETARCH" >&2; exit 1 ;; \
      esac; \
      curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo sys.zip "https://dl.google.com/android/repository/sys-img/google_apis/$zip"; \
      echo "$sha  sys.zip" | sha256sum -c -; \
      unzip -q sys.zip "$dir/system.img"; \
      rm sys.zip; \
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
      rm system.ext4 cmds; \
      test -f /out/system/lib64/libndk_translation.so; \
      test -f /out/system/lib64/arm64/libc.so; \
      test -f /out/system/bin/arm64/linker64; \
    fi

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
    aapt2 dump resources "$scr" | grep -q 'array/config_ethernet_interfaces'; \
    aapt2 dump overlayable "$scr" | grep -q 'name="ServiceConnectivityResourcesConfig"'; \
    sh /rro/overlay.sh /rro/connectivity.xml PopcanNoEthernetConnectivity /rro/connectivity-res -I "$scr"

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS init
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd ./cmd
COPY proto ./proto
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/popcan-init ./cmd/popcan-init && \
    CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/popcan-net ./cmd/popcan-net
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/popcan-data ./cmd/popcan-data
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/popcan-web ./cmd/popcan-web
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/popcan-storage ./cmd/popcan-storage
COPY NOTICE THIRD-PARTY-GO ./
COPY scripts/go-licenses.sh ./scripts/
RUN sh scripts/go-licenses.sh collect /licenses

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS vendor
ARG TARGETARCH
ARG NDK_TRANSLATION
COPY --from=redroid /vendor/bin/gpu_config.sh /vendor/build.prop /in/
COPY --from=redroid /odm/etc/build.prop /in/odm.prop
COPY --from=redroid /system/build.prop /in/system.prop
COPY --from=redroid /system/product/etc/build.prop /in/product.prop
COPY --from=redroid /system/system_ext/etc/build.prop /in/system_ext.prop
COPY --from=emu /ndk_translation.prop /in/
COPY build/boot-props.sh build/abi.sh build/memory/lmkd.sh build/memory/lmkd.prop /
RUN set -eux; \
    mkdir -p /out/vendor/bin /out/odm/etc /out/system/product/etc /out/system/system_ext/etc; \
    grep -q '^    setprop ro.hardware.gralloc redroid$' /in/gpu_config.sh; \
    sed "s/^    setprop ro.hardware.gralloc redroid\$/    setprop ro.hardware.gralloc popcan/" /in/gpu_config.sh > /out/vendor/bin/gpu_config.sh; \
    grep -q "^    setprop ro.hardware.gralloc popcan\$" /out/vendor/bin/gpu_config.sh; \
    cp /in/build.prop /out/vendor/build.prop; cp /in/odm.prop /out/odm/etc/build.prop; \
    grep -qx 'persist.sys.usb.config=adb' /in/system.prop; \
    sed 's/^persist\.sys\.usb\.config=adb$/persist.sys.usb.config=none/' /in/system.prop > /out/system/build.prop; \
    grep -qx 'ro.debuggable=1' /in/system.prop; \
    sed -i 's/^ro\.debuggable=1$/ro.debuggable=0/' /out/system/build.prop; \
    if grep -h '^ro.debuggable=' /in/build.prop /in/odm.prop /in/product.prop /in/system_ext.prop; then exit 1; fi; \
    grep -qx 'ro.dalvik.vm.enable_uffd_gc=true' /in/product.prop; \
    sed 's/^ro\.dalvik\.vm\.enable_uffd_gc=true$/ro.dalvik.vm.enable_uffd_gc=false/' /in/product.prop > /out/system/product/etc/build.prop; \
    grep -qx 'ro.dalvik.vm.enable_uffd_gc=false' /out/system/product/etc/build.prop; \
    grep -qx 'ro.control_privapp_permissions=disable' /in/system_ext.prop; \
    sed 's/^ro\.control_privapp_permissions=disable$/ro.control_privapp_permissions=enforce/; /^# TODO(b\/78105955)/d' /in/system_ext.prop > /out/system/system_ext/etc/build.prop; \
    if grep -h '^ro.control_privapp_permissions=' /in/build.prop /in/odm.prop /in/system.prop /in/product.prop; then exit 1; fi; \
    sh /abi.sh "$TARGETARCH" "$NDK_TRANSLATION" /in/ndk_translation.prop /out/vendor/build.prop /out/odm/etc/build.prop /out/system/build.prop; \
    grep -qx 'ro.boot.use_redroid_c2=1' /out/vendor/build.prop; \
    printf 'ro.adb.secure=1\ndalvik.vm.jdwp-provider=none\n' >> /out/vendor/build.prop; \
    printf 'ro.logd.kernel=false\nro.logd.auditd=false\nro.camera.enableLazyHal=true\n' >> /out/vendor/build.prop; \
    sh /boot-props.sh /out/vendor/build.prop /in/system.prop; \
    sh /lmkd.sh /lmkd.prop /out/vendor/build.prop /out/system/build.prop /out/odm/etc/build.prop /out/system/product/etc/build.prop

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS rc
COPY --from=redroid /system/etc/init/hw/init.rc /vendor/etc/init/redroid.common.rc /system/etc/init/wifi.rc /system/etc/init/wificond.rc /system/etc/init/incidentd.rc /system/etc/init/init-debug.rc /system/etc/init/tradeinmode.rc /system/etc/init/tombstoned.rc /system/etc/init/atrace.rc /system/etc/init/atrace_userdebug.rc /system/etc/init/hw/init.usb.rc /system/etc/init/hw/init.usb.configfs.rc /vendor/etc/init/rild.rc /in/
COPY --from=redroid /system/etc/init/perfetto.rc /system/etc/init/traced_perf.rc /system/etc/init/heapprofd.rc /system/etc/init/dmesgd.rc /system/etc/init/profcollectd.rc /system/etc/init/llkd.rc /in/
COPY build/memory/services.sh /
RUN set -eux; \
    mkdir -p /out; \
    grep -q '^    write /proc/sys/kernel/sysrq 0$' /in/init.rc; \
    grep -q '^    write /proc/sys/kernel/modprobe' /in/init.rc; \
    grep -q '^    write /proc/sys/vm/mmap_min_addr 32768$' /in/init.rc; \
    grep -q '^    write /proc/sys/kernel/pid_max' /in/redroid.common.rc; \
    grep -q '^    mount debugfs debugfs /sys/kernel/debug mode=755$' /in/redroid.common.rc; \
    for f in init.rc redroid.common.rc; do \
      sed -E '/^\s*write \/proc\/sys\/(kernel|vm|fs|abi|debug|dev|user)\//d' "/in/$f" > "/out/$f"; \
      if grep -E 'write /proc/sys/' "/out/$f" | grep -v '/proc/sys/net/'; then exit 1; fi; \
    done; \
    grep -qx '    chmod 0755 /sys/kernel/tracing' /in/init.rc; \
    grep -qx 'service console /system/bin/sh' /in/init.rc; \
    sed -i -E 's#^    chmod 0755 /sys/kernel/tracing$#    chmod 0751 /sys/kernel/tracing#; /^service console /,/^$/d; /^on init && property:ro\.debuggable=1$/,/^$/d' /out/init.rc; \
    if grep -E '^service console |^    start console$' /out/init.rc; then exit 1; fi; \
    for f in atrace.rc atrace_userdebug.rc; do \
      grep -q '^    chmod 0666 /sys/kernel/tracing/' "/in/$f"; \
      sed 's/^    chmod 0666 /    chmod 0640 /' "/in/$f" > "/out/$f"; \
      if grep -E '^ *chmod 0?[0-7]*[2367] ' "/out/$f" | grep -v '^    chmod 0222 /sys/kernel/\(debug/\)\?tracing/trace_marker$'; then exit 1; fi; \
    done; \
    sed -i '/^    mount debugfs debugfs \/sys\/kernel\/debug mode=755$/d' /out/redroid.common.rc; \
    : > /out/wifi.rc; \
    grep -q '^    mount debugfs debugfs /sys/kernel/debug$' /in/init-debug.rc; \
    : > /out/init-debug.rc; \
    grep -q '^service adbd /system/bin/adbd ' /in/init.usb.rc; \
    sed -E '/^service adbd /,/^$/d; /^    (start|stop) adbd$/d; /^# adbd is /d' /in/init.usb.rc > /out/init.usb.rc; \
    sed -E '/^    (start|stop) adbd$/d; /^on property:init\.svc\.adbd=stopped$/,/^$/d' /in/init.usb.configfs.rc > /out/init.usb.configfs.rc; \
    grep -q '^    stop adbd$' /in/tradeinmode.rc; \
    : > /out/tradeinmode.rc; \
    if grep adbd /out/*.rc; then exit 1; fi; \
    grep -qx '    socket tombstoned_intercept seqpacket 0666 system system' /in/tombstoned.rc; \
    sed 's/^    socket tombstoned_intercept seqpacket 0666 /    socket tombstoned_intercept seqpacket 0660 /' /in/tombstoned.rc > /out/tombstoned.rc; \
    for f in wificond.rc incidentd.rc rild.rc; do \
      awk '{print} /^service (wificond|incidentd|vendor\.ril-daemon) / {print "    disabled"}' "/in/$f" > "/out/$f"; \
      grep -q '^    disabled$' "/out/$f"; \
    done; \
    sh /services.sh /in /out

FROM scratch AS licenses
COPY --from=init /licenses/ /go/

FROM redroid AS assembled
COPY --from=emu /out/ /
COPY --from=rc --chown=0:0 --chmod=644 /out/init.rc /system/etc/init/hw/init.rc
COPY --from=rc --chown=0:0 --chmod=644 /out/init.usb.rc /out/init.usb.configfs.rc /system/etc/init/hw/
COPY --from=rc --chown=0:0 --chmod=644 /out/tradeinmode.rc /out/tombstoned.rc /system/etc/init/
COPY --from=rc --chown=0:0 --chmod=644 /out/atrace.rc /out/atrace_userdebug.rc /system/etc/init/
COPY --from=rc --chown=0:0 --chmod=644 /out/wifi.rc /system/etc/init/wifi.rc
COPY --from=rc --chown=0:0 --chmod=644 /out/init-debug.rc /system/etc/init/init-debug.rc
COPY --from=rc --chown=0:0 --chmod=644 /out/wificond.rc /system/etc/init/wificond.rc
COPY --from=rc --chown=0:0 --chmod=644 /out/incidentd.rc /system/etc/init/incidentd.rc
COPY --from=rc --chown=0:0 --chmod=644 /out/perfetto.rc /out/traced_perf.rc /out/heapprofd.rc /out/dmesgd.rc /out/profcollectd.rc /out/llkd.rc /system/etc/init/
COPY --from=rc --chown=0:0 --chmod=644 /out/redroid.common.rc /out/rild.rc /vendor/etc/init/
COPY --from=vendor --chown=0:2000 --chmod=755 /out/vendor/bin/gpu_config.sh /vendor/bin/gpu_config.sh
COPY --from=vendor --chown=0:0 --chmod=600 /out/vendor/build.prop /vendor/build.prop
COPY --from=vendor --chown=0:0 --chmod=600 /out/odm/etc/build.prop /odm/etc/build.prop
COPY --from=vendor --chown=0:0 --chmod=600 /out/system/build.prop /system/build.prop
COPY --from=vendor --chown=0:0 --chmod=600 /out/system/product/etc/build.prop /system/product/etc/build.prop
COPY --from=vendor --chown=0:0 --chmod=644 /out/system/system_ext/etc/build.prop /system/system_ext/etc/build.prop
COPY --chown=0:2000 --chmod=755 vendor/bin/redroid.c2.sh vendor/bin/popcan-cacerts.sh vendor/bin/popcan-services.sh vendor/bin/popcan-contacts.sh vendor/bin/popcan-shutdown.sh /vendor/bin/
COPY --chown=0:0 --chmod=644 vendor/etc/init/popcan-c2.rc vendor/etc/init/popcan-device.rc vendor/etc/init/popcan-cacerts.rc vendor/etc/init/popcan-net.rc vendor/etc/init/popcan-services.rc vendor/etc/init/popcan-contacts.rc vendor/etc/init/popcan-shutdown.rc /vendor/etc/init/
COPY --from=chromium --chown=0:0 --chmod=644 /out/webview.apk /system/product/app/webview/webview.apk
COPY --from=chromium --chown=0:0 --chmod=644 /out/chromium.apk /system/product/app/Chromium/Chromium.apk
COPY --from=apps-build --chown=0:0 --chmod=644 /out/device.apk /system/priv-app/PopcanDevice/PopcanDevice.apk
COPY --from=apps-build --chown=0:0 --chmod=644 /out/printspooler.apk /system/app/PopcanPrint/PopcanPrint.apk
COPY --from=microg --chown=0:0 --chmod=644 /out/GmsCore.apk /system/priv-app/GmsCore/GmsCore.apk
COPY --from=microg --chown=0:0 --chmod=644 /out/FakeStore.apk /system/priv-app/FakeStore/FakeStore.apk
COPY --from=store --chown=0:0 --chmod=644 /out/PopcanStore.apk /system/priv-app/PopcanStore/PopcanStore.apk
COPY --from=services-build --chown=0:0 --chmod=644 /out/services.jar /system/framework/services.jar
COPY --from=contacts-build --chown=0:0 --chmod=644 /out/ContactsProvider.apk /system/priv-app/ContactsProvider/ContactsProvider.apk
COPY --from=downloads-build --chown=0:0 --chmod=644 /out/DownloadProvider.apk /system/priv-app/DownloadProvider/DownloadProvider.apk
COPY --from=privapp --chown=0:0 --chmod=644 /out/ /system/etc/permissions/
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
COPY --from=bluetooth --chown=0:0 --chmod=644 / /vendor/etc/permissions/
COPY --chown=0:0 --chmod=644 build/permissions/android.hardware.telephony.gsm.xml /vendor/etc/permissions/
COPY --from=camera --chown=0:0 / /vendor/
COPY --from=gralloc --chown=0:0 / /vendor/
COPY --from=hwcomposer --chown=0:0 / /vendor/
COPY --from=nfc --chown=0:0 / /vendor/
COPY --chown=0:2000 --chmod=755 vendor/bin/popcan-wifi.sh /vendor/bin/popcan-wifi.sh
COPY --chown=0:0 --chmod=644 vendor/etc/init/popcan-wifi.rc /vendor/etc/init/popcan-wifi.rc
COPY --from=rro --chown=0:0 /out/system/ /system/
COPY --from=init /out/popcan-init /popcan-init
COPY --from=init --chown=0:0 --chmod=700 /out/popcan-net /vendor/bin/popcan-net
COPY --from=init --chown=0:0 --chmod=755 /out/popcan-data /vendor/bin/popcan-data
COPY --chown=0:0 --chmod=644 vendor/etc/init/popcan-data.rc /vendor/etc/init/
COPY --from=init --chown=0:2000 --chmod=750 /out/popcan-web /vendor/bin/popcan-web
COPY --chown=0:0 --chmod=644 vendor/etc/init/popcan-web.rc /vendor/etc/init/
COPY --from=init --chown=0:0 --chmod=700 /out/popcan-storage /vendor/bin/popcan-storage
COPY --chown=0:0 --chmod=644 vendor/etc/init/popcan-storage.rc /vendor/etc/init/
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

FROM sdk AS mediaplayer-build
COPY --from=redroid /system/lib64/libmediaplayerservice.so /in/
COPY build/mediaplayer/patch.py /
RUN mkdir -p /out/system/lib64 && python3 /patch.py /in/libmediaplayerservice.so /out/system/lib64/libmediaplayerservice.so

FROM sdk AS adb-build
ARG TARGETARCH
COPY --from=redroid /system/lib64/libandroid_servers.so /in/
COPY build/adb/pairing.c build/adb/pairing.map build/adb/build.sh /w/
RUN sh /w/build.sh

FROM sdk AS init-build
ARG TARGETARCH
COPY --from=redroid /system/bin/init /in/
COPY build/init/peer.c build/init/peer.h build/init/build.sh /w/
RUN sh /w/build.sh

FROM capped AS full
COPY --from=netd --chown=0:2000 /out/system/bin/ /system/bin/
COPY --from=servicemanager-build --chown=0:0 /out/system/lib64/ /system/lib64/
COPY --from=mediaplayer-build --chown=0:0 /out/system/lib64/ /system/lib64/
COPY --from=adb-build --chown=0:0 /out/system/lib64/ /system/lib64/
COPY --from=init-build --chown=0:0 /out/system/lib64/ /system/lib64/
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

FROM ${DEBIAN_IMAGE} AS dexopt
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends unzip e2fsprogs && rm -rf /var/lib/apt/lists/*
COPY --from=prune /rootfs/system /chroot/system
COPY --from=redroid /system/framework /stock-fw
COPY build/dexopt/dexopt.sh /
RUN sh /dexopt.sh

FROM sdk AS probe-build
ARG TARGETARCH
ARG PRINT_VERSION=1.0.0
ARG PRINT_SHA256=1d5c7f3135a1bba661fc373fd72e11eb0a4adbb3396787826dd8e4190d5d9edd
RUN set -eux; mkdir -p /w/app/libs; \
    curl --retry 5 --retry-delay 5 --retry-all-errors -fsSLo print.aar "https://dl.google.com/android/maven2/androidx/print/print/$PRINT_VERSION/print-$PRINT_VERSION.aar"; \
    echo "$PRINT_SHA256  print.aar" | sha256sum -c -; \
    unzip -p print.aar classes.jar > /w/app/libs/print.jar; rm print.aar
COPY apps/probe/ /w/app/
COPY apps/build.sh /w/
RUN set -eux; sh /w/build.sh /w/app probe; \
    sed -i 's/android:authorities="app.popcan.probe.files"/android:authorities="app.popcan.probe.second.files"/' /w/app/AndroidManifest.xml; \
    RENAME=app.popcan.probe.second sh /w/build.sh /w/app probe-second; \
    [ "$(aapt2 dump packagename /out/probe-second.apk)" = app.popcan.probe.second ]

FROM scratch AS probe
COPY --from=probe-build /out/probe.apk /out/probe-second.apk /

FROM sdk AS fixtures-build
COPY apps/fixtures/build.sh /w/
COPY --from=apps-build /key/ /key/
RUN sh /w/build.sh

FROM scratch AS fixtures
COPY --from=fixtures-build /out/ /

FROM scratch AS source
COPY NOTICE LICENSE /
COPY LICENSES/ /LICENSES/
COPY docs/SOURCE.md /README.md
COPY --from=store-source /out/ /

FROM --platform=$BUILDPLATFORM ${DEBIAN_IMAGE} AS version
ARG POPCAN_VERSION=dev
RUN set -eu; mkdir /out; printf '%s\n' "$POPCAN_VERSION" | grep -qxE '[A-Za-z0-9._+-]{1,64}'; printf '%s\n' "$POPCAN_VERSION" > /out/version

FROM prune AS layers
ARG NDK_TRANSLATION
ARG POPCAN_VERSION=dev
COPY --from=dexopt --chown=0:0 /out/system/ /rootfs/system/
COPY --from=version --chown=0:0 --chmod=644 /out/version /rootfs/system/etc/popcan/version
COPY build/layers/split.sh build/no-translation.sh /
RUN --mount=type=bind,from=redroid,target=/base set -eux; \
    sh /no-translation.sh /rootfs "$NDK_TRANSLATION" "$POPCAN_VERSION"; \
    sh /split.sh /rootfs /base /layers; \
    (cd /rootfs && getcap -r . 2>/dev/null | sort) > /caps.rootfs; \
    for l in /layers/*; do (cd "$l" && getcap -r . 2>/dev/null); done | sort > /caps.layers; \
    diff /caps.rootfs /caps.layers

FROM scratch
COPY --link --from=layers /layers/01-apex/ /
COPY --link --from=layers /layers/02-apex/ /
COPY --link --from=layers /layers/03-libraries/ /
COPY --link --from=layers /layers/04-fonts/ /
COPY --link --from=layers /layers/05-framework/ /
COPY --link --from=layers /layers/06-base/ /
COPY --link --from=layers /layers/07-boot-image/ /
COPY --link --from=layers /layers/08-services-jar/ /
COPY --link --from=layers /layers/09-chromium/ /
COPY --link --from=layers /layers/10-webview/ /
COPY --link --from=layers /layers/11-services/ /
COPY --link --from=layers /layers/12-popcan/ /
ENTRYPOINT ["/popcan-init"]
CMD ["qemu=1", "androidboot.hardware=redroid", "androidboot.redroid_gpu_mode=guest", "androidboot.use_memfd=true"]

