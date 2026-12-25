# Questions

What only the maintainer can decide. Each has a recommended answer; an answered question moves to `DECISIONS.md`.

## 3. Re-sign the platform with private keys?

The base (and so the Popcan system app, DECISIONS 6) is signed with AOSP's public test keys: anyone can build an app that holds platform signature permissions on this image. For a device the owner controls end to end this matters little, but it is the main gap to a "real phone". **Recommended:** keep test keys for now; consider re-signing every APK and APEX with keys generated at build time once Popcan needs Play Integrity-like guarantees, which redroid will not give anyway.

## 4. Keys bound to biometric authentication

The fake HALs return hardware auth tokens with a zero MAC, so `BiometricPrompt` without a `CryptoObject` works and keystore keys that require biometric authentication cannot be used. Making them work needs a KeyMint that trusts the HALs' tokens. **Recommended:** leave it until an app Popcan targets needs it; most sign-in flows use `BiometricPrompt` alone.

## 5. Bluetooth on arm64

Bluetooth is off on arm64 because redroid's arm64 sim HAL is an ASan build that crashes (DECISIONS 11). **Recommended:** keep it off on arm64; if a Popcan feature needs Bluetooth there, build the sim HAL ourselves without sanitizers.

## 6. Android 15 as a fallback

Only Android 16 is built. **Recommended:** add `15` only if a target app or a host kernel needs it; the Dockerfile's version-specific stages were removed, so it would be a new set of pins and guards.

## 7. Starting a stopped clone profile again while another runs

With two or more clone profiles running, the main user's media provider keeps the storage session of a stopped profile open, and starting that profile again hangs Android's storage until the watchdog restarts `system_server` (DECISIONS 102). **Recommended:** until the media provider is patched to end every clone's session, have the panel keep at most one clone profile running at a time (stop the others before starting one, and let `profiles.ensure` refuse otherwise); patching the media provider is a larger change to a mainline module and needs its own decision.

## 8. A cached-apps freezer without binder freezing

Android's cached-apps freezer can't run in a container because the binder driver's freeze ioctls look processes up by their pid in the host's pid namespace: the call finds nothing or the wrong process, so the image never makes it and reports the freezer as unsupported (DECISIONS 107, 146). It would save CPU for apps that wake up in the background, not memory. A `services.jar` patch could freeze cached apps through `cgroup.freeze` alone, but then a synchronous binder call into a frozen app blocks its caller until Android thaws the app, and nothing in Android expects that. `apps.freeze` already freezes that way (DECISIONS 110), but only apps a client chose to freeze, which it thaws before using them; a freezer would do it to every cached app, which anything may call at any time. **Recommended:** keep it off; idle agents' apps are frozen on purpose with `apps.freeze`, thawed before a push or a call is expected to reach them. Revisit if the binder driver learns pid namespaces upstream, or if measured background CPU on a phone with many apps becomes a problem.

## 9. Rendering less for a slow live screen

A stream's `maxFps` lowers what is encoded and sent but not what Chromium and SurfaceFlinger render (DECISIONS 113), and rendering is most of the cost of a watched phone. Lowering it needs SurfaceFlinger to give apps a slower VSync: a frame rate override per uid (`ISurfaceComposer::setOverrideFrameRate`, what Android's game mode uses) set by the system app while the slowest stream runs, or a display mode with a longer period chosen at boot. Recommended: try the per-uid override for the app on top of a streamed display, measured with the same 60 s scroll on a 2-vCPU host, and keep it only if the phone's CPU drops by at least a quarter at 10 frames a second.
