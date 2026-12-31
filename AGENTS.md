# Agent guide

Read [docs/RULES.md](docs/RULES.md) first: the rules of every popcan-app repository, synced from formula. Then [docs/PLAN.md](docs/PLAN.md) and [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). [docs/DECISIONS.md](docs/DECISIONS.md) records what was decided and why; [docs/QUESTIONS.md](docs/QUESTIONS.md) lists what the maintainer still has to decide, each with a recommended answer.

This repository builds Popcan's Android 16 image, `ghcr.io/popcan-app/device:16`, for `linux/amd64` and `linux/arm64`: redroid's 64-bit-only base with the Popcan system app (home, recents, keyboard, control socket), fake fingerprint and face HALs, Chromium as browser and WebView, a simulated Wi-Fi, a consumer-set device identity and the system apps Popcan doesn't use removed. It never changes the host: no kernel modules loaded, no sysctls written outside the container's own network namespace. Popcan's server runs it with its Docker provider and reaches the device API only from a sidecar container that shares Android's network namespace.

Status: the arm64 image builds and boots unprivileged in a Lima VM, and every check in [README.md](README.md#verified) passes there; CI boots the amd64 image and runs the integration suite on it before a release (DECISIONS 98). Popcan is Android's active `AutofillService` and fills credentials from the portal (DECISIONS 105), hands typed ones to it and does both for Credential Manager (popcan DECISIONS 523, 524). The control protocol is [docs/PROTOCOL.md](docs/PROTOCOL.md), version 1; its versioning rules are in [docs/PROTOCOL.md](docs/PROTOCOL.md#versioning). Run `make check` before considering a change done.

## Layout

- `Dockerfile`: every change to redroid as a build stage; what the image embeds is pinned in `versions/16.yaml` (checked and turned into build arguments by `cmd/pins`)
- `cmd/popcan-init`: the entrypoint (cgroup isolation, sysctl guard, device identity, the dumpable filter, then `/init`)
- `cmd/devicectl`: reference client of the control protocol
- `cmd/popcan-net`: root helper that steers apps' traffic by uid into route and MITM listeners (nf_tables, policy routing), driven by the system app over `@popcan.net`
- `cmd/popcan-data`: root helper with only SETUID, SETGID, KILL and DAC_READ_SEARCH that reads logs as `log` and exports, imports and queries app data as the app, driven by the system app over `@popcan.data`
- `cmd/popcan-web`: helper running as `shell` that reads Chromium's and debuggable WebViews' pages over their DevTools sockets (snapshot, Markdown, forms, cookies, storage) and starts Android's compilation of apps, driven by the system app over `@popcan.web`
- `cmd/popcan-storage`: root helper that watches the mount table and keeps the binds between user 0's and the clones' shared storage right (DECISIONS 132), frees a stopping clone's files for `system_server` over `@popcan.storage` (DECISIONS 143), and tells the system app over `@popcan.saved` which files on the shared storage became whole (DECISIONS 178)
- `internal/peer`: the SO_PEERCRED check helpers use to admit only root and the system app
- `apps/device`: the Popcan system app `app.popcan.device` (Java, built with the SDK's `javac`, `d8` and `aapt2` by `apps/build.sh`); host tests of its plain-Java parts in `apps/device/test` run in the image build
- `apps/device/res-translations`: the system app's strings vendored from popcan-app/translations by `make translations` (`scripts/translations.sh`); never edited by hand, `make check` verifies them
- `apps/printspooler`: the print spooler `com.android.printspooler` in place of Android's: turns every print job into a PDF in `Download` at once (DECISIONS 178); built with the system app and with its strings
- `apps/probe`: a test app with a text field, a `BiometricPrompt`, a WebView activity, a contacts reader (`--es contacts <query>`), a writer of calendars in accounts of its own (`--es calendar <title>`; `drop` removes them), a camera reader (`--es camera back|front`, optional `--es preview surface|texture`), a tone player (`--es tone <Hz>`, with `seconds`, `usage` and `capture`), a data writer (`--es write <bytes>` into its files and cache), a file it keeps open (`--es hold <path>`), a directory of empty files (`--es fill <dir> --es count <n>`), a permission check as the app sees it (`--es perms CAMERA,…`), an activity that asks for the camera in Android's own dialog and logs the answer (`.CameraActivity`), a bottom sheet with the system's dim behind it that lets touches through to the activity (`--es sheet`; `--es sheet <ms>` closes it on Back after sliding it out for that long, logging touches on it), a focusable popup menu with no exit transition that closes on a touch outside it (`--es popup`), a row of four items of which a strip shows one and a half (`--es row`), a view that draws its text and its elements itself, after `<ms>`, and tells accessibility nothing (`--es silent <ms>`), a focused view that is no text field and logs the keys it gets (`--es keys`), whether an app sees a screen reader, every change of it and whether Popcan is in the list of enabled services (`--es reader`), a text and a field in a box marked as sensitive for accessibility (`--es sensitive`), two untouchable overlays at alpha 0.8 over every app, which need the overlay access (`--es overlay`), App Links for `links.popcan.test`, a request for all-files access (`MANAGE_EXTERNAL_STORAGE`), what the binder driver answers a native program of the app to its version and freezer calls (`--es binder ''`), what a native program of the app finds of a debug build and which namespaces and mounts it gets (`--es inside ''`), a native stack dump of a copy of toybox it can't read, which starts at the host's `fs.suid_dumpable` (`--es dump ''`), a print the way apps do it or with a fault (`--es print view|web|helper|letter|landscape|many|hang-layout|fail-layout|fail-write|leave|cancel|wait-cancel|flood|rubbish|empty|die|exported|let-go|away|twice|again|burst|knock --es name <n>`; those from `exported` on write as a WebView does, the last one as a page that prints by itself again and again), a file saved the way apps do it (`--es save media|many|path|slow|part|download:<url> --es name <n>`), a page in a WebView (`--es web <url>`) and a blocked main thread (`--es block <seconds>`), a login form whose code field has the given autofill hint (`--es login <hint>`, an empty one leaves out every hint, `--es focus user|password|code`), a name and a password on two screens (`--es steps`), a password request to Credential Manager (`--es password create|get`), a passkey request (`--es passkey create|get`, `--es rp`, taken back by the app after `--es takeback <ms>`), notifications and network checks run as an app uid, DNS lookups through the resolver included (started by `popcanprobe://run?...` URIs, results in its log), built as the `probe` target, never shipped, also as `app.popcan.probe.second` for tests that need two apps
- `apps/fixtures`: test packages for the installer (split bundles in every format, packages the device must refuse), built as the `fixtures` target, never shipped
- `build/biometrics`: fake AIDL fingerprint and face HALs in one process (C++, NDK)
- `build/adb`: empty stand-ins for the two adb libraries `libandroid_servers.so` links against; the image has no adbd
- `build/init`: the library preloaded into init that keeps apps from setting properties (DECISIONS 185); `peer_test.c` runs in `make check`
- `build/gralloc`: `gralloc.popcan.so`, the guest-mode gralloc module that adds YUV 4:2:0 and BLOB buffers on top of the base's `gralloc.redroid` (DECISIONS 63)
- `build/camera`, `build/kernel-compat`, `build/caps`, `build/netd`, `build/servicemanager`: patches inherited from the redroid-derived base the repository started from
- `build/contacts`: the ContactsProvider rewrite that filters what each app reads (`PopcanVisibility`, DECISIONS 59)
- `build/downloads`: the DownloadProvider patch that opens each download with sockets and lookups of the app that asked (`PopcanDownloads`, DECISIONS 153)
- `build/mediaplayer`: guards against what the server of a stream can end Android's media server with (DECISIONS 152, 153)
- `build/rro`, `build/sysconfig`, `build/permissions`: static overlays, package allowlists, privileged permissions (`build/permissions/check.py` fails the build when an allowlist and a manifest differ)
- `build/memory`: lmkd's settings (`lmkd.prop`, appended by `lmkd.sh`) and `services.sh`, which removes the triggers of the tracing and profiling daemons; `test.sh` runs in `make check`
- `build/prune/prune.sh`: the system apps, GPU drivers and the Bluetooth simulator removed before `FROM scratch`
- `build/no-translation.sh`: fails a build to publish that holds a translator of ARM code or asks for one (DECISIONS 138)
- `build/layers/split.sh`: divides the finished root file system into the image's layers, stable ones first (DECISIONS 127, 149); `test.sh` runs in `make check` on Linux
- `build/chromium/fetch.sh`: Chromium and WebView downloads with their guards; `policies.sh` fails the build when that Chromium lacks one of the fixed settings in `PopcanBrowser.java` (DECISIONS 181)
- `build/play`: microG and Popcan Store downloads with theirs (checksum, package, signer, ABI)
- `vendor/`: init scripts and shell services copied into `/vendor`
- `it/`: the integration suite (`//go:build it`), driven by `scripts/it.sh` (on the machine running `make`) and `scripts/it-host.sh` (on the Docker host)
- `scripts/it-shard.sh`: the parts CI divides the suite into; what no part names runs in `rest`, so a new test always runs (`it-shard_test.sh`)
- `scripts/image-changed.sh`: whether anything but documents changed since the published image; a push that only changes documents builds, boots and publishes nothing (DECISIONS 129)
- `scripts/go-licenses.sh`, `scripts/check-licenses.sh`: the licence texts the build puts under `/system/etc/popcan/licenses/`; `THIRD-PARTY-GO` lists the Go modules in the image
- `scripts/measure-reading.sh`: CPU and memory of a phone at rest, for comparing the positions of reading (DECISIONS 131)
- `scripts/binder-majors.sh`: the device majors of the kernel's binder driver, C or Rust, for `boot.sh` and CI; `scripts/browser-behind.sh`: the nightly check that the pinned browser release is the newest
- `scripts/boot.sh`: runs the image the way Popcan's server does; `check-fast.sh` and `fuzz.sh` come from `formula sync`

## Commands

- `make check`: the gate (Go tests and vet for linux, shell syntax, `formula check`)
- `make root-tests`: the tests of `cmd/popcan-net` that need root and a real kernel, each in a fresh privileged container on a Linux Docker host; a CI job of its own
- `make vuln`: `go mod verify` and govulncheck over the linux build, a CI job of its own
- `make image`: one platform, `PLATFORM=linux/arm64` by default; run it in the Lima VM, not on the Mac
- `make licenses`, `make source`: build only the licence stages (and check them) or the GPL source target into `bin/`
- `make boot`: `scripts/boot.sh` with the local image
- `make probe`: builds `apps/probe` into `bin/probe.apk`
- `make fixtures`: builds `apps/fixtures` into `bin/fixtures`
- `make it`: the integration suite in `it/` against a booted image, from a sidecar through `proto` only ([README](README.md#integration-suite)); the Lima VM `$LIMA_INSTANCE` by default (`IT_HOST=lima:<vm>` names another), which waits for the boot lock `/tmp/popcan-lima-boot.lock`; `IMAGE=…` tests a published image, `IT_RUN=…` a subset, `IT_SHARD=…` one part of CI's, `IT_HOST=local` runs on a Linux Docker host with binder
- `make network`: the integration tests that talk to Google Play (`it/play_test.go`, build tag `network`), same variables as `make it`, no gate
- `make translations`: vendors the system app's strings from `../translations`; `make translations-drift` reports upstream changes since the pinned commit

## Rules for this repository

- Source available under the PolyForm Shield License 1.0.0, never "open source" (LIC-2, DECISIONS 68). A file adapted from elsewhere, and every component added to the image, keeps its licence and is listed in `NOTICE` in the same change (LIC-5, IMG-6).
- Patch upstream files in a build stage with `sed`, guarded by a `grep` that fails the build when upstream changes, instead of committing copies.
- Every name that is ours is Popcan's: properties, boot arguments, rc services, HALs, sockets and libraries. Code, comments and docs never name the projects this image grew out of; Chromium and its WebView come from popcan-app/browser (DECISIONS 92).
- microG (Apache-2.0) and Popcan Store (GPL-3.0-only) enter the image only as released binaries pinned in `versions/16.yaml`; never copy GPL code here. Nothing may turn them on but `services.configure` (DECISIONS 93).
- The store is spoken to only over its published protocol (`docs/PROTOCOL.md` in popcan-app/store): don't read its sources to write `Store*.java`. Its replies are untrusted: every decoder in `StoreReply.java` has caps and a target in `StoreReplyFuzz` (DECISIONS 96).
- The control socket is a trust boundary: only root, shell and system peers are accepted, and editor fields and anything an app puts in a prompt are untrusted display text (SEC-2).
- What agents and skills may not see or do is decided on the phone: `Agents` wraps every call marked `as:"agent"`, and the plain rules are in `AgentPolicy` (DECISIONS 124). A new method that shows a screen, or names an app in a parameter other than `package`, needs a line there and in `AgentPolicyTest`.
- Android runs the system app once more in a clone profile for its autofill and passkeys. That copy starts nothing of its own (`App.onCreate`) and hands every request to the main user's process through `Clones$Provider`, which takes the profile from the caller's uid (DECISIONS 141).
- The `AutofillService` is a parse boundary (SEC-2): the app-supplied `AssistStructure` an autofill request carries is parsed only in `Autofill`/`AutofillFields`/`AutofillTargets`/`AutofillSaves`, with caps on the fields it reports, and nothing in it (package name, web domain, field text) raises trust — the web domain is honoured only for the pinned Chromium via `TrustedChromium`/`AutofillIdentity` (DECISIONS 105).
- Changing what the image needs from the host or the container spec means changing Popcan's provider (`internal/devices/docker` in popcan-app/popcan) and `scripts/boot.sh` in the same piece of work.
- An image change is verified by booting it with `scripts/boot.sh` in the Lima VM and running the checks in `README.md#verified`; afterwards `docker system prune -af --volumes` and `fstrim` the VM.
