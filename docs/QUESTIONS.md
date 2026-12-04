# Questions

What only the maintainer can decide. Each has a recommended answer; an answered question moves to `DECISIONS.md`.

## 1. When does the repository become public?

The registry already lists `device` as public under Apache-2.0, like redroid and holtdroid-redroid, and the image will be pulled by Popcan users. GitHub's repository is private until the maintainer decides. A private repository's ghcr package is private too, so users could not pull it. **Recommended:** make the repository and the package public together, once Molo pulls `ghcr.io/popcan-app/device:16` in its own tests.

## 2. GPL-2.0 nftables in the image

The simulated Wi-Fi uses Alpine's `nft` (GPL-2.0) and its libraries. Distributing the binary obliges offering its source. **Recommended:** keep it and publish, next to each release, the Alpine source package versions used (the `net` stage can print them); or replace the two NAT rules nft sets with a tiny netlink tool of our own under Apache-2.0 later.

## 3. Re-sign the platform with private keys?

The base (and so the Popcan system app, DECISIONS 6) is signed with AOSP's public test keys: anyone can build an app that holds platform signature permissions on this image. For a device the owner controls end to end this matters little, but it is the main gap to a "real phone". **Recommended:** keep test keys for now; consider re-signing every APK and APEX with keys generated at build time once Popcan needs Play Integrity-like guarantees, which redroid will not give anyway.

## 4. Keys bound to biometric authentication

The fake HALs return hardware auth tokens with a zero MAC, so `BiometricPrompt` without a `CryptoObject` works and keystore keys that require biometric authentication cannot be used. Making them work needs a KeyMint that trusts the HALs' tokens. **Recommended:** leave it until an app Popcan targets needs it; most sign-in flows use `BiometricPrompt` alone.

## 5. Bluetooth on arm64

Bluetooth is off on arm64 because redroid's arm64 sim HAL is an ASan build that crashes (DECISIONS 11). **Recommended:** keep it off on arm64; if a Popcan feature needs Bluetooth there, build the sim HAL ourselves without sanitizers.

## 6. Android 15 as a fallback

Only Android 16 is built. **Recommended:** add `15` only if a target app or a host kernel needs it; the Dockerfile's version-specific stages were removed, so it would be a new set of pins and guards.

## 7. A deploy key for formula in this repository's CI

label's CI checks formula out with a read-only deploy key (`FORMULA_DEPLOY_KEY`). This repository's workflow runs `make formula` only when that secret exists, so until then CI runs lint and tests and `formula check` runs locally only. Creating a key is a new credential, so it waits for the maintainer. **Recommended:** add a read-only deploy key to popcan-app/formula and its private half as `FORMULA_DEPLOY_KEY` in popcan-app/device.
