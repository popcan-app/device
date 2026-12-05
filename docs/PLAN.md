# Plan

## Done (2026-12-04)

- Android 16 image for `linux/amd64` and `linux/arm64` from redroid's `16.0.0_64only` base, derived from an earlier redroid-based image, with system apps pruned before `FROM scratch`.
- The Popcan system app: home, recents, the zero-height keyboard with a configurable inset, the control socket ([PROTOCOL.md](PROTOCOL.md), version 1).
- Fake fingerprint and face HALs answered from the portal.
- Chromium 159 as the default browser and its WebView as the WebView provider.
- Simulated Wi-Fi (`FizzBuzz`) joined at boot; runtime device identity and MAC addresses.
- CI building both architectures natively with a registry cache, signing and attesting the merged image.
- arm64 verified by booting in a Lima VM ([README.md](../README.md#verified)).

## Next

1. Popcan's server (popcan-app/popcan) speaks the control protocol from its sidecar, with no adb: answers `biometric.prompt` from the portal, types through `ime.*`, sets the inset for phone clients. Popcan is not changed by this repository.
2. Popcan pulls `ghcr.io/popcan-app/device:16` and passes `POPCAN_*` identity from the device profile.
3. An `it` suite (`make it`) that boots the image in the Lima VM and runs the checks in the README automatically.
4. Bump procedure for Chromium and redroid pins: one change updating `versions/16.yaml`, every checksum and the guards.
5. The open questions in [QUESTIONS.md](QUESTIONS.md).
