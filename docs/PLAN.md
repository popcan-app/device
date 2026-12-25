# Plan

## Done (2026-12-04)

- Android 16 image for `linux/amd64` and `linux/arm64` from redroid's `16.0.0_64only` base, derived from an earlier redroid-based image, with system apps pruned before `FROM scratch`.
- The Popcan system app: home, recents, the zero-height keyboard with a configurable inset, the control socket ([PROTOCOL.md](PROTOCOL.md), version 1).
- Fake fingerprint and face HALs answered from the portal.
- Chromium 159 as the default browser and its WebView as the WebView provider.
- Simulated Wi-Fi (`FizzBuzz`) joined at boot; runtime device identity and MAC addresses.
- CI building both architectures natively with a registry cache, signing and attesting the merged image.
- arm64 verified by booting in a Lima VM ([README.md](../README.md#verified)).

## Done since

- Popcan's server drives the phone through the control protocol alone, from its sidecar, and passes the identity from the device profile.
- The integration suite in `it/` boots the image in a Lima VM (`make it`) and in CI before a release.
- Browser pins are raised by `scripts/bump-browser.sh`, checked against the release's attestation; every pin lives in `versions/16.yaml`.

## Next

1. Lower what a watched phone renders ([QUESTIONS.md](QUESTIONS.md) 9).
2. The other open questions in [QUESTIONS.md](QUESTIONS.md).
