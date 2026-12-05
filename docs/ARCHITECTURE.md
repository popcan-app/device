# Architecture

## Build

The `Dockerfile` is a chain of stages; what the image embeds (redroid, the emulator system image, Chromium and WebView, Mesa) is pinned in `versions/16.yaml`, which `cmd/pins` validates and turns into build arguments (`make image`, CI's `make check` job). Build tools (NDK, SDK, AOSP sources, base images) stay pinned in the `Dockerfile`'s `ARG` defaults.

```
redroid 16.0.0_64only ─┐
sdk (NDK, build-tools, android.jar, aapt2) ─┬─ camera-build ── camera HAL
                                            ├─ biometrics-build ── fingerprint and face HALs
                                            ├─ sensors-build ── sensors HAL
                                            ├─ apps-build ── app.popcan.device (platform test key)
                                            ├─ chromium ── Chromium + WebView APKs, guarded
                                            ├─ emu ── Wi-Fi HAL, wpa_supplicant from the emulator image
                                            ├─ rro ── static overlays
                                            └─ kernel-compat-build, servicemanager-build
init (Go) ── popcan-init, popcan-net (per-app routes), popcan-data, popcan-web
assembled ─ compat ─ capped ─ full ─ prune ─ FROM scratch
```

`apps-build` first compiles and runs the system app's host tests (`apps/device/test`, plain Java with no Android classes, such as the split selection of the installer), so a failing test fails the image build. Each patch of an upstream file is a `sed` guarded by a `grep`, so the build fails when upstream changes instead of shipping a silently unpatched image. Toolchains and the SDK run on `linux/amd64` (Google ships them only for x86_64), so on an arm64 builder they run emulated; CI builds both architectures on amd64 runners and caches every stage in the registry (DECISIONS 13).

## Boot

1. The container runtime starts `/popcan-init` with the boot arguments (`CMD`) and the `POPCAN_*` environment.
2. popcan-init reads the identity and the CA certificates, isolates its cgroup, guards the node's sysctls, creates loop devices if missing, binds the identity build.prop over `/system/product/etc/build.prop`, stages the CAs in `/dev/.popcan-ca`, mounts the staged system packages into a copy of `/system/priv-app` and deletes removed ones, runs `popcan-net -guard` to record the container's network and apply the app isolation table `inet popcan_guard`, starts its `--guard` child, confines Android with the AppArmor profile of the same name when there is one, and execs `/init` with `popcan.*` arguments removed and `androidboot.serialno` added.
3. Android boots. `popcan-cacerts` (post-fs-data) adds the staged CAs to the system and user trust stores. `popcan-signatures` (post-fs-data) binds `/system/framework/popcan/services.jar` over the stock `services.jar` when the system app's override flag is set. `popcan-net` (post-fs-data) probes what nf_tables takes and puts back the persisted per-app routes before zygote starts any app. `popcan-data` (post-fs-data) starts the log and app data helper. `popcan-web` (post-fs-data) starts as `shell` and waits on `@popcan.web`. `popcan-wifi` (post-fs-data) builds the router namespace, the radios and the access point and joins `FizzBuzz` once WifiService is up. The biometric HALs start with the other vendor HALs.
4. `app.popcan.device` is persistent: it starts with system_server, sets the device name and the default input method, opens `@popcan.device` and connects to the HALs' sockets; it keeps the screen on and unlocked and every volume stream at maximum.

## Components inside Android

| Component | Where | Talks to |
|---|---|---|
| popcan-init | `/popcan-init` | Linux only, before Android |
| Signature override | `/system/framework/popcan/services.jar` (stock `services.jar` plus `SignatureOverride`), bound by `/vendor/bin/popcan-signatures.sh` | runs inside system_server on boots where the system app's flag is set |
| Popcan system app | `/system/priv-app/PopcanDevice` | framework APIs, `@popcan.device`, `@popcan.camera.feed`, `@popcan.microphone`, `@popcan.packages`, `@popcan.screen`, `@popcan.files`, `@popcan.logs`, `@popcan.appdata` (clients); PackageInstaller sessions, `@popcan.biometrics.*`, `@popcan.sensors`, `@popcan.camera`, `@popcan.nfc` (HALs), `@popcan.net` (popcan-net), `@popcan.web` (popcan-web), `@popcan.data` (popcan-data) |
| Fingerprint and face HALs | `/vendor/bin/hw/android.hardware.biometrics.*-service.popcan` | framework over binder, the system app over their sockets |
| Sensors HAL | `/vendor/bin/hw/android.hardware.sensors-service.popcan` | the framework's event FMQ, the system app over `@popcan.sensors` |
| NFC HAL | `/vendor/bin/hw/android.hardware.nfc-service.popcan` (an NCI 2 controller simulator; `NFC=on`) | Android's NFC stack (`com.android.nfcservices`) over binder, the system app over `@popcan.nfc` |
| Camera HAL | `/vendor/bin/hw/android.hardware.camera.provider-popcan` (back and front) | frames from the system app over `@popcan.camera` |
| popcan-net | `/vendor/bin/popcan-net` (root, NET_ADMIN and NET_RAW), state in `/data/vendor/popcan-net/state.json` | the system app over `@popcan.net`; the kernel's nf_tables (tables `inet popcan_route` and `inet popcan_guard`) and rtnetlink (ip rule pref 9600, table 9600) |
| popcan-data | `/vendor/bin/popcan-data` (root with SETUID, SETGID, KILL and DAC_READ_SEARCH only; its workers run as the app or as `log`, without capabilities) | the system app over `@popcan.data`; logd through `logcat -B`, `/system/bin/sqlite3`, apps' data directories |
| Wi-Fi | `/vendor/bin/popcan-wifi.sh`, hostapd, dnsmasq, nft in `/vendor/popcan-net` | the kernel's `mac80211_hwsim` |
| popcan-web | `/vendor/bin/popcan-web` (`shell`, no capabilities) | the system app over `@popcan.web`; Chromium's and debuggable WebViews' DevTools sockets (`@chrome_devtools_remote`, `@webview_devtools_remote_<pid>`) |
| Chromium, WebView | `/system/product/app/Chromium`, `/system/product/app/webview` | links reach Chromium through the system app's `BrowserRouter` (the browser role), one Chromium window per display |

## Trust

- The control socket accepts root, shell and system peers only; anything else is closed before a byte is read. Whoever reaches adb already controls the device, so the socket adds no capability.
- adbd runs as root for debugging and needs an authorized key (`ro.adb.secure=1`). App uids (every Android user's apps, SDK sandboxes and isolated processes) can't reach it, or any listener port popcan-net knows, or the container's own interfaces and subnets: the table `inet popcan_guard` rejects them on the output path, before any accept, from before Android starts; popcan-init stops the container if the kernel refuses it. The same goes for `169.254.0.0/16` (cloud metadata) and any extra subnet the portal sets, such as the Docker host's other addresses. The runtime's resolvers stay reachable on port 53. Root, system, shell and the sidecars are not app uids and are unaffected; the system app is an app uid (it has no shared uid) and is guarded like any app, which costs it nothing because it reaches the helpers and the sidecar over unix sockets only. A rule at priority 9503 sends traffic addressed to `eth0`'s subnets through the main table, so root and the sidecar reach the container network (another container, the Popcan server) without binding to `eth0`'s address; an app's traffic there is still rejected by the guard.
- `@popcan.nfc` accepts root and the system app's uid only. The HAL runs as `nfc`, parses every NCI packet from the NFC stack and every line from the system app with length checks, and answers an unknown or malformed command with an NCI status instead of failing; tags, cards and APDUs from the portal reach apps only as NFC data, as a real tag's would.
- `@popcan.packages` follows the same rule. An upload is a size-capped file in the system app's device-protected storage, written only after the free space is checked; archives are read with caps on entries, APKs, OBB files and expanded sizes, entry names are never used as paths (OBB files keep only a checked base name, under the installed package's own name), and APK manifests are read by the framework's parser. APKs reach PackageInstaller unchanged, so Android verifies their signatures as for any install; the system app's own checks only fail early. App labels, names and permissions from uploads are untrusted display text.
- System packages are stored by the system app and mounted by popcan-init as root before Android starts, so popcan-init trusts nothing in the store it hasn't checked: the store, `state.json` and the package files must belong to the system app's uid (from `packages.list`) and not be writable by others, `state.json` is size-capped and strictly parsed, file names are a fixed pattern (`base.apk`, `split_*.apk`, `lib/<isa>/*.so`), every file's size and SHA-256 must match and nothing else may be in a package's directory. Packages are bound read-only into `/system/priv-app` only; the image's own entries stay as they are, and a package that is part of the image, the platform's shared uids and the system app itself are refused. A system package runs privileged like the image's own apps, which is why the portal must warn first (PROTOCOL.md, System packages).
- The camera feed and microphone sockets follow the same rule; `@popcan.camera` accepts only cameraserver (the HAL) and root. Frames and audio from the portal are decoded by the system app, so a malformed stream can at worst fail its decoder or drop the feed.
- Everything an app supplies (editor hints, labels, package names in `ime.start`, prompts, email, SMS and dial requests with their attachments, UI tree text) is untrusted display text for the portal (RULES SEC-2).
- Identity values come from the operator and are validated before they reach a build.prop: no line breaks, restricted codenames, well-formed MACs.
- CA certificates come from the operator like the identity: only CA certificates pass popcan-init, and they are trusted for that boot only. Whoever sets them can intercept the device's TLS, which is their purpose.
- `@popcan.net` steers any app's traffic, so popcan-net accepts only root and the uid `packages.list` gives `app.popcan.device`, checked with SO_PEERCRED on every connection; SELinux doesn't protect abstract sockets here. It steers only app uids (10000 to 29999) the system app names, never a range, so root, system, the network stack and sidecars stay direct and no listener can loop into itself. What it applies is validated as a whole and refused otherwise.
- `@popcan.screen`, `@popcan.files`, `@popcan.logs` and `@popcan.appdata` follow the control socket's peer rule. Screen streams mirror a display into an encoder in the system app; a client's options are bounded numbers. `files.*` and `@popcan.files` stay inside shared storage by canonical path, refuse `..` and apps' `Android/data` and `Android/obb`, and write through the media storage view, so they can do what a file manager with all-files access can, no more.
- `@popcan.data` gives other apps' private data and every app's logs, so popcan-data accepts only root and the system app's uid (SO_PEERCRED against `packages.list`, as popcan-net). It holds no capability that opens files: every file operation runs in a child with the target app's uid and groups and no capabilities, so planted symlinks and hard links reach only what that app could; the child is non-dumpable and gets the external-storage groups only when it exports or imports `external` or `obb`, so the app can't ptrace it to borrow them, and the worker still refuses archive names with `..`, absolute paths or paths through symlinks. Logs are read as `log`. Queries run sqlite3 read-only in safe mode as the app. The system app reports each app data operation as `appdata.audit`.
- `ca.add` trusts a certificate for apps that accept user CAs at once; like `POPCAN_CA_CERTS` it is for whoever controls the portal, and CAs from the variable can't be removed at runtime.
- Abstract socket names have no owner here, so any app can bind a name nobody holds. Servers check their clients (SO_PEERCRED) and clients check their servers: the system app connects to popcan-net and popcan-data only if the peer is root, to popcan-web only if it is `shell`, and to the HALs only if the peer is not an app uid; its own listeners retry a bind that fails instead of giving up, and `hello` reports its uid, which a client pins with `proto.PeerDialer` (`devicectl -peer-uid`) so an app that grabs `@popcan.device` while the system app restarts gets nothing from the portal.
- `@popcan.web` reads and changes any web page's content, cookies and storage, so popcan-web accepts only root and the system app's uid, checked like popcan-net's. It runs as `shell` because Chromium and WebView admit a DevTools client only as root, shell or the app's own uid; it reaches only sockets with a DevTools name whose server is the browser itself (Chromium's uid for `chrome_devtools_remote*`, the named process for `webview_devtools_remote_<pid>`), so an app can't pose as a browser and receive URLs or forge pages, and it never injects script except `web.eval`, which the system app refuses unless the portal turned it on with a reason, and reports on every call (`web.evaluated`); the helper accepts `eval` only from the system app. WebViews of apps that don't allow debugging stay out of reach unless the operator boots with `POPCAN_BUILD_TYPE=userdebug`. Page titles, URLs and content are untrusted display text.
- The signature override lets a chosen app make others believe it has a certificate it names, which is why it is off by default, takes a portal action to turn on, and is then per app: the permission it checks is `signature|development`, so only the system app (and adb) can grant it, and the system app takes it back from any app the portal didn't choose. It changes only what `getPackageInfo` reports; `checkSignatures`, signature permissions and shared uids still use the real certificate, so no app gains a permission from it. The flag lives in the system app's storage, so whoever controls the portal or adb controls it.
- The image never writes the host: sysctls outside the container's network namespace are guarded, and no module is loaded from inside.

## What the host must provide

| Need | Why | Without it |
|---|---|---|
| binder in the kernel (`binder_linux` or built-in binderfs) | Android's IPC | no boot |
| loop devices (`/dev/loop-control`, block major 7) | APEX activation | no boot |
| capabilities in `scripts/boot.sh` (Android's list plus `MKNOD`), its seccomp profile or the default one | init and its services | no boot |
| `mac80211_hwsim` loaded with `radios=0` | simulated Wi-Fi | no Wi-Fi; the uplink is Ethernet `eth1` |
| `/dev/dma_heap/system` | screen encoding with software rendering | no screen stream |
| `nft_reject_inet` and `nft_fib_inet` (autoloaded like the others) | app isolation (`inet popcan_guard`) | no boot: popcan-init refuses to start Android without it |
| `nft_redir`, `nft_tproxy` with `nf_tproxy_ipv4`/`ipv6`, IPv6 NAT, on the host (the kernel autoloads them on the first rule where it may, as it does for popcan-wifi's masquerade) | per-app routes (`net.*`) | without REDIRECT no app can be steered; without TPROXY a route's UDP other than DNS is rejected (`available` in `net.state`) |
