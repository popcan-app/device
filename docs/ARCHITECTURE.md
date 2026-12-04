# Architecture

## Build

The `Dockerfile` is a chain of stages; pins live in `versions/16.env` and are passed as build arguments (the base image's digest is also the `REDROID_IMAGE` default).

```
redroid 16.0.0_64only ─┐
sdk (NDK, build-tools, android.jar, aapt2) ─┬─ camera-build ── camera HAL
                                            ├─ biometrics-build ── fingerprint and face HALs
                                            ├─ apps-build ── app.popcan.device (platform test key)
                                            ├─ chromium ── Chromium + WebView APKs, guarded
                                            ├─ emu ── Wi-Fi HAL, wpa_supplicant from the emulator image
                                            ├─ rro ── static overlays
                                            └─ kernel-compat-build, servicemanager-build
init (Go) ── popcan-init
assembled ─ compat ─ capped ─ full ─ prune ─ FROM scratch
```

Each patch of an upstream file is a `sed` guarded by a `grep`, so the build fails when upstream changes instead of shipping a silently unpatched image. Toolchains and the SDK run on `linux/amd64` (Google ships them only for x86_64), so on an arm64 builder they run emulated; CI builds both architectures on amd64 runners and caches every stage in the registry (DECISIONS 13).

## Boot

1. The container runtime starts `/popcan-init` with the boot arguments (`CMD`) and the `POPCAN_*` environment.
2. popcan-init reads the identity and the CA certificates, isolates its cgroup, guards the node's sysctls, creates loop devices if missing, binds the identity build.prop over `/system/product/etc/build.prop`, stages the CAs in `/dev/.popcan-ca`, starts its `--guard` child, confines Android with the AppArmor profile of the same name when there is one, and execs `/init` with `popcan.*` arguments removed and `androidboot.serialno` added.
3. Android boots. `popcan-cacerts` (post-fs-data) adds the staged CAs to the system and user trust stores. `popcan-wifi` (post-fs-data) builds the router namespace, the radios and the access point and joins `FizzBuzz` once WifiService is up. The biometric HALs start with the other vendor HALs.
4. `app.popcan.device` is persistent: it starts with system_server, sets the device name and the default input method, opens `@popcan.device` and connects to the HALs' sockets.

## Components inside Android

| Component | Where | Talks to |
|---|---|---|
| popcan-init | `/popcan-init` | Linux only, before Android |
| Popcan system app | `/system/priv-app/PopcanDevice` | framework APIs, `@popcan.device` (clients), `@popcan.biometrics.*` (HALs) |
| Fingerprint and face HALs | `/vendor/bin/hw/android.hardware.biometrics.*-service.popcan` | framework over binder, the system app over their sockets |
| Camera HAL | `/vendor/bin/hw/android.hardware.camera.provider-popcan` | frames from `@holtdroid-camera` |
| Wi-Fi | `/vendor/bin/popcan-wifi.sh`, hostapd, dnsmasq, nft in `/vendor/popcan-net` | the kernel's `mac80211_hwsim` |
| Chromium, WebView | `/system/product/app/Chromium`, `/system/product/app/webview` | |

## Trust

- The control socket accepts root, shell and system peers only; anything else is closed before a byte is read. Whoever reaches adb already controls the device, so the socket adds no capability.
- Everything an app supplies (editor hints, labels, package names in `ime.start`, prompts) is untrusted display text for the portal (RULES SEC-2).
- Identity values come from the operator and are validated before they reach a build.prop: no line breaks, restricted codenames, well-formed MACs.
- CA certificates come from the operator like the identity: only CA certificates pass popcan-init, and they are trusted for that boot only. Whoever sets them can intercept the device's TLS, which is their purpose.
- The image never writes the host: sysctls outside the container's network namespace are guarded, and no module is loaded from inside.

## What the host must provide

| Need | Why | Without it |
|---|---|---|
| binder in the kernel (`binder_linux` or built-in binderfs) | Android's IPC | no boot |
| loop devices (`/dev/loop-control`, block major 7) | APEX activation | no boot |
| capabilities in `scripts/boot.sh` (Android's list plus `MKNOD`), its seccomp profile or the default one | init and its services | no boot |
| `mac80211_hwsim` loaded with `radios=0` | simulated Wi-Fi | no Wi-Fi; the uplink is Ethernet `eth1` |
| `/dev/dma_heap/system` | screen encoding with software rendering | no screen stream |
