# Popcan device image

Android 16 in a container for [Popcan](https://popcan.app): redroid's 64-bit-only base prepared to be driven from a web panel. Published as `ghcr.io/popcan-app/device:16` (also `:16-<commit sha>` and `:latest`) for `linux/amd64` and `linux/arm64`.

What it adds to redroid:

- **The Popcan system app** (`app.popcan.device`): the home screen, recents, the keyboard and the control socket `@popcan.device` ([docs/PROTOCOL.md](docs/PROTOCOL.md), version 1). Launcher3 and LatinIME are gone.
- **Contacts and calendar synced by the portal**: the system contacts and calendar sit under a local `Popcan` account the portal pushes to and pulls app edits from over the socket. Settings and Contacts stay installed for the intents apps rely on, but have no launcher entry.
- **Passkeys from the portal**: the system app is Android's credential provider; apps asking Credential Manager for a passkey see the portal's passkeys, and the portal signs each sign-in and registration, so private keys never reach the device.
- **Notifications in the portal**: every notification is forwarded with its texts, icons and actions; the portal opens, answers (inline reply), dismisses or snoozes it, and the device's shade and heads-up stay off.
- **Email, SMS and calls handed to the portal**: `mailto:`, `sms:` and `tel:` requests from apps and links arrive in the portal with recipients, subject, body and attachments, and the portal's answer goes back to an app that waits for one; the device has no mail, messaging or dialer app of its own.
- **Camera and microphone from the portal**: a back and a front camera show the portal's stream (JPEG frames, raw I420 or H.264) or a still picture, and every recording hears the portal's audio; events say when an app opens a camera or starts recording, so the portal streams only then.
- **Sensors, location and settings from the portal**: an accelerometer, magnetometer, gyroscope, light, barometer, proximity and step counter whose readings the portal sets (Android fuses rotation and orientation from them), a location reported by every provider, and the screen rotation, battery, languages, time zone, 12/24-hour clock, dark theme, Material You accent, airplane mode and Wi-Fi, all over the control socket.
- **NFC from the portal**: NDEF tags (NTAG213/215/216 and Type 4) held to the phone, read and written by apps, ISO-DEP cards whose APDUs the portal answers, and a reader that talks to apps' host card emulation services, through a simulated NCI controller Android's own NFC stack drives.
- **One UI tree for native screens and the web**: the accessibility tree of every window and display, with WebView and Chromium pages in it, found by role and name or by what surrounds them (inside a card that says "Sale", next to a price), captured as PNG, and acted on by element (click, text, scroll into view) with waiting for a settled element on the device, plus `ui.changed` events; no adb or uiautomator process.
- **Apps installed by the system app**: the portal uploads an APK, the APKs of one package, an XAPK, APKS (bundletool, SAI) or APKM over `@popcan.packages`, and the device picks the splits it needs (ABI, density, languages), checks package, SDK level, ABIs, signature and version against what is installed, installs the original APKs through a PackageInstaller session with runtime permissions granted, and copies OBB files; list, inspect and uninstall too (see [docs/PROTOCOL.md](docs/PROTOCOL.md#packages)).
- **System packages a user supplies**: the same uploads staged as privileged system apps on the data volume, mounted into `/system/priv-app` by popcan-init from the next boot, and removed with their data at the boot after removal; the image ships none (see [docs/PROTOCOL.md](docs/PROTOCOL.md#system-packages), including the warning the portal must show).
- **Signature override, opt-in**: an app that requests `FAKE_PACKAGE_SIGNATURE` and names a certificate in `fake-signature` meta-data is reported with that certificate, only after the portal turned the override on (it takes effect at the next boot; other boots run the stock `services.jar`) and chose that app; no package names or keys are built in, and nothing touches attestation or root detection (see [docs/PROTOCOL.md](docs/PROTOCOL.md#signature-override), including the warning).
- **Per-app network routes**: any app can be sent through a VPN location or a MITM while the others stay direct, decided by the socket's uid in Android's own kernel rules (no VpnService, no visible tun), with QUIC and DNS following the app and `net.owner` naming the app behind any connection a listener accepted (see [docs/PROTOCOL.md](docs/PROTOCOL.md#network-routes)). The listeners come from a sidecar in the container's network namespace.
- **Virtual displays with parallel input**: the portal creates extra screens, launches an app on each and drives them at once with taps, swipes, multi-touch gestures and keys, each display with its own focus and input queue.
- **Root certificates from the operator**: CAs in `POPCAN_CA_CERTS` are trusted by apps and Chromium for that boot, with no "network may be monitored" notification (see [Certificates](#certificates)).
- **Frida from boot, for root only**: frida-server runs from the first boot under another name, behind a socket only adb reaches (see [Frida](#frida)).
- **Always on, always loud**: the screen never sleeps and there is no lock screen or screensaver, so a stream never goes black; every volume stream stays at maximum and unmuted, with the ringer on normal, and is put back whenever something changes it. The portal's client sets its own volume.
- **A keyboard that takes no space**: the default input method has height 0, so apps keep the whole screen while the portal types; `ime.setInset` reserves an empty area for phone clients with their own keyboard. Any script works: text is committed as given (`commitText`, composing, deletion, selection, key events, editor actions), and the focused editor's input type, action, hint and locales are reported back.
- **Fingerprint and face unlock answered from the portal**: fake AIDL HALs with working enrolment; when an app calls `BiometricPrompt`, the socket raises `biometric.prompt` and the portal answers `match` or `no_match`.
- **Chromium 159** ([holtdroid/chromium-builds](https://github.com/holtdroid/chromium-builds)) behind the system app's browser router (a Chromium window per display, opened on the display of the app that asked) and its WebView as the system WebView, both checked at build time for checksum, package, signer, ABI and uncompressed libraries.
- **Wi-Fi from boot**: a simulated access point `FizzBuzz` the device joins at boot, with no privileges beyond Android's own (see [Wi-Fi](#wi-fi)).
- **A device identity set by whoever runs it**: model, manufacturer, brand, device, build number, fingerprint, serial, device name and MAC addresses, at runtime (see [Identity](#identity)).
- **Fewer system apps**, removed before the final `FROM scratch` so the download shrinks: the list is in [docs/DECISIONS.md](docs/DECISIONS.md) (4).
- Kept from the redroid-derived base the repository started from: adbd as root (for debugging only: apps can't reach it, see [App isolation](#app-isolation)), Codec2 software video encoders, a camera HAL (now with a front camera, fed by the system app over `@popcan.camera`), an init wrapper that keeps Android off the node's cgroups and sysctls, capability trimming for unprivileged containers, Android 16 on mainline kernels (ashmem and uname shims), the userfaultfd GC, fewer first-boot packages, and minimal system bars behind `androidboot.popcan_bars=minimal`.

## Running it

The host kernel needs binder (`modprobe binder_linux` on Ubuntu, from `linux-modules-extra`); for Wi-Fi also `modprobe mac80211_hwsim radios=0`. Nothing else on the host changes. [scripts/boot.sh](scripts/boot.sh) runs the image the way Popcan's Docker provider does, without `--privileged`:

```sh
IMAGE=ghcr.io/popcan-app/device:16 bash scripts/boot.sh
adb connect 127.0.0.1:5555
```

That is: `--cap-drop ALL` plus Android's capabilities and `MKNOD`, `apparmor=unconfined`, the devices `/dev/fuse`, `/dev/net/tun`, `/dev/loop-control` and `/dev/null` as `/dev/kmsg` (plus `/dev/dma_heap/system` when the host has it, for the screen stream with software rendering), the device cgroup rules `b 7:* rwm` and `c <binder major>:* rwm`, a private cgroup namespace and a volume on `/data`. `SECCOMP=<profile.json>` sets the seccomp profile; the verification below used an Android profile built on Docker's default.

### Identity

Set with `POPCAN_<KEY>` environment variables or `popcan.<key>=<value>` boot arguments (arguments win). popcan-init writes them into the `ro.*` properties before Android's init starts, for this boot only; nothing is baked in.

| Key | Default | Sets |
|---|---|---|
| `manufacturer` | `Popcan` | `ro.product.manufacturer` and every partition's |
| `brand` | `popcan` | `ro.product.brand`, fingerprint |
| `model` | `Popcan One` | `ro.product.model` (`Build.MODEL`) |
| `device` | `one` | `ro.product.device`, `ro.build.product`, fingerprint |
| `product` | `popcan_one` | `ro.product.name`, fingerprint |
| `board` | the device | `ro.product.board` |
| `device_name` | the model | Settings' device name, the Bluetooth name |
| `build_id` | Android's (`BP2A.250605.031.A3`) | `ro.build.id`, display id, fingerprint |
| `incremental` | `1` | `ro.build.version.incremental` |
| `build_type`, `build_tags` | `user`, `release-keys` | `ro.build.type`, `ro.build.tags` |
| `build_user`, `build_host` | `popcan` | `ro.build.user`, `ro.build.host` |
| `fingerprint` | built from the above | `ro.build.fingerprint` and every partition's |
| `serial` | random, kept in `/data` | `ro.serialno` (`androidboot.serialno`) |
| `wifi_mac` | random, kept in `/data` | `wlan0`'s address (`WifiInfo`) |
| `bt_mac` | Android's | `persist.service.bdroid.bdaddr` (amd64; arm64 has no Bluetooth) |
| `wifi_ssid` | `FizzBuzz` | the simulated network |

Values are checked: no line breaks, codenames limited to letters, digits, `.`, `_` and `-`, MACs as `02:00:00:12:34:56`; an unknown `POPCAN_` variable stops the boot. Build-time and unchangeable: the Android version and security patch of the redroid base, the ABI, and `ro.debuggable=1`, which adbd as root needs. No default contains `redroid`, `userdebug`, `test-keys` or `sdk`.

### Certificates

`POPCAN_CA_CERTS` holds one or more PEM CA certificates (real newlines or `\n` escapes, at most 32). popcan-init checks that each is a CA and stages them; at `post-fs-data` they are added, for this boot only, to copies of the system trust store (`/apex/com.android.conscrypt/cacerts` and `/system/etc/security/cacerts`, bound over the originals) and to user 0's added CAs, which the system app approves so no "network may be monitored" notification appears. Apps trust them as system CAs, including apps whose network security config ignores user CAs; Chromium and WebView, which trust only their own root store plus user CAs, trust them through the user copy. Removing a certificate from the variable removes it at the next boot; CAs a user installed themselves are left alone.

### Frida

frida-server (version in [`versions/16.yaml`](versions/16.yaml)) starts as soon as Android has booted (`sys.boot_completed`) and stays up; init restarts it if it exits. Connect through adb:

```sh
adb forward tcp:27042 localfilesystem:/dev/socket/pcinstr/control
frida-ps -H 127.0.0.1:27042
frida -H 127.0.0.1:27042 -f com.example.app    # spawn, or -n / -p to attach
```

The client must be the same Frida version. Nothing listens on TCP or on an abstract socket an app could reach: the relay `pcinstrd` runs frida-server (`pcinstr`) in a network namespace of its own and passes connections from `/dev/socket/pcinstr/control` (root, 0600) into it. Spawning works because the relay also forwards the socket zygote's children report to, renamed from `frida-zymbiote-*` to `pcinstr-zygote-*` in the binary. Apps can't see root processes (`/proc` is mounted `hidepid=invisible`), and no socket or process they can list is named after Frida; Frida's own traces appear only inside a process someone instruments.

### Wi-Fi

With `mac80211_hwsim` loaded, the image creates two radios inside its own network namespace, moves one into a private router namespace running hostapd and dnsmasq, and joins it as soon as WifiService is up. The uplink is NATed through the container's `eth0`.

| Option | Host needs | Container needs | Result |
|---|---|---|---|
| `mac80211_hwsim radios=0` (used) | the module loaded once | `NET_ADMIN`, `SYS_ADMIN` (already in Android's list) | real 802.11 association, any SSID, configurable MAC |
| `virt_wifi` | the module | `NET_ADMIN` | a fake connected network whose SSID is fixed in the kernel (`VirtWifi`) |
| none | nothing | nothing | no Wi-Fi; the uplink appears as Ethernet `eth1` |

No option needs more than redroid already does; radios live in the container's network namespace and disappear with it. The image never loads a module itself.

### App isolation

Apps can't reach root adbd, the sidecars' listener ports or the container's own network: popcan-init applies popcan-net's table `inet popcan_guard` before Android starts and stops the container if the kernel refuses it. Every app uid of every user is rejected on port 5555 and on each route, DNS and MITM listener port (plus the ports set with `net.isolation.set`) at any of the device's own addresses, loopback included, and on the interfaces and subnets the container runtime created, except DNS to its resolvers. Root, system, shell and sidecars are unaffected; apps keep the internet through Wi-Fi and every other loopback port. adbd also needs an authorized key (`ro.adb.secure=1`): `scripts/boot.sh` installs `~/.android/adbkey.pub` (or `ADB_KEY`). Details: [cmd/popcan-net](cmd/popcan-net/README.md#app-isolation), [docs/DECISIONS.md](docs/DECISIONS.md) (34).

## Verified

On 2026-12-04 the arm64 image was built and booted in a Lima VM (Ubuntu, kernel 7.0, 6 vCPU on Apple Silicon) with `scripts/boot.sh` and that seccomp profile, unprivileged, then checked over adb:

- `sys.boot_completed=1` 8 s after `docker run` on a fresh volume; about 830 MiB of memory once idle. Image 848 MB compressed.
- Launcher3, LatinIME, Provision, ManagedProvisioning, Browser2, Calendar, Music, QuickSearchBox, Traceur, BasicDreams, EasterEgg, WallpaperCropper, MtpService, DynamicSystemInstallationService and PrintRecommendationService absent (`pm path`).
- `dumpsys webviewupdate`: current provider `com.android.webview` 159.0.8154.58. Role holders: browser `org.chromium.chrome` (159.0.8154.58), home `app.popcan.device`. Opening `http://example.com` starts `ChromeTabbedActivity`. Recents component `app.popcan.device/.RecentsActivity`, and `recents.show` and the home key switch between recents and home.
- `cmd wifi status`: connected to `FizzBuzz` (and to `CanOfWorms` with `POPCAN_WIFI_SSID`), the network is `WIFI CONNECTED` in `dumpsys connectivity`; `WifiInfo` MAC equals `POPCAN_WIFI_MAC`.
- Identity overrides (`Galaxy A05`/`samsung`, `Pixel 8a`/`Google`): `getprop` shows the model, manufacturer, brand, device, product, build id, incremental, serial and `brand/product/device:16/id/incremental:user/release-keys` fingerprint; Settings' device name follows `popcan.device_name`.
- Default input method `app.popcan.device/.Keyboard`. In a test app's text field the keyboard window frame is 0 px high; with `ime.setInset {"dp":260}` it is 683 px and back to 0 with `{"px":0}`. `ime.commit` of Russian, Chinese, Korean and emoji text, `ime.compose` + `ime.finishCompose`, `ime.key` (backspace) and `ime.action` reached the app; `ime.start` reported input type, action `send` and hint.
- `biometric.enroll` for fingerprint and face; a `BiometricPrompt` (`BIOMETRIC_STRONG`) raised `biometric.prompt`, `no_match` gave the app `onAuthenticationFailed`, `match` gave `onAuthenticationSucceeded` (type biometric). With face only, `match` succeeds after the prompt's Confirm tap, Android's default for face unless the app calls `setConfirmationRequired(false)`.
- File capabilities survive the prune stage: `run-as` and `simpleperf_app_runner` keep `cap_setgid,cap_setuid=ep` (also diffed at build time).
- adb through the published port (`docker run -p`) connects.
- Contacts and calendar sync: `contacts.push` of a contact with phones, a custom-labelled email, organization and note shows up in `content://com.android.contacts`; an edit from the shell comes back in `contacts.pull` with the portal's id and version, a stale `localVersion` is refused by `contacts.ack`, the right one clears it. `calendar.pushCalendars` and `calendar.push` of a single and a weekly event (`rrule` + `duration`) expand into instances with reminders; a deletion on the device comes back as `deleted` and the ack removes it. `contacts.changed` and `calendar.changed` fire on device edits. Settings has no launcher entry, while `android.settings.SETTINGS` and `APPLICATION_DETAILS_SETTINGS` still open; `apps.list` leaves Settings and Contacts out. The system app holds the contacts and calendar permissions from first boot.
- Passkeys, with `devicectl authenticator` as the portal and the probe app calling Credential Manager: the system sheet offers "Popcan passkeys" for creation and sign-in, registration returns a `none` attestation, and the assertion verifies like a relying party would (challenge, `android:apk-key-hash` origin, rpId hash, flags UP/UV/BE/BS, sign counter, ES256 signature). A refusal reaches the app as `NotAllowedError`; with no client connected or for another rpId, Popcan offers nothing.
- Notifications: a probe notification with a content intent, a button and an inline-reply action arrives as `notification.posted` with its channel, texts and actions; `notifications.action` fires the button and delivers the reply text to the app's receiver, `notifications.open` opens the app, `snooze` hides and reposts it, `dismiss` removes it, each with `notification.removed`; the small and app icons come back as PNG. With `hideOnDevice` SystemUI's disable flags are `0x60000` / `0x4` and `cmd statusbar expand-notifications` does not open the shade; `hideOnDevice:false` clears them.

- Root certificates: with a test CA in `POPCAN_CA_CERTS` it is in both system stores and in user 0's added CAs under OpenSSL's subject hash; the probe app's `HttpsURLConnection` and Chromium load a server signed by it and reject one signed by another CA, and no "network may be monitored" notification is posted. Booted again without the variable, the CA is gone from every store.
- Virtual displays: three displays from `display.create`, an app launched on each with `display.launch`; swipes sent with `wait:false` to all three overlapped in time in the apps' touch logs, a two-finger `input.touch` arrived as `POINTER_DOWN`/`POINTER_UP`, `input.key` reached the focused app of its display only, `display.screenshot` returned the app's frame, and `display.remove` destroyed its activity.

- Frida 17.30.2: `pcinstrd` and `pcinstr` run as root once boot completes, with the control socket `/dev/socket/pcinstr/control` (root, 0600) the only way in; nothing listens on TCP. Through `adb forward … localfilesystem:` the Python client of the same version lists processes, attaches to the system app and runs a script, and spawns Chromium (`-f`), which resumes and stays up. After `pkill pcinstr` init restarts the pair and clients reconnect. As an app uid (no `readproc`) neither process is visible, `/proc/net/unix` holds no name containing `frida`, and `/dev/socket/pcinstr` can't be listed.

- Email, SMS and dial requests: `SENDTO mailto:`, `SEND message/rfc822`, `SENDTO smsto:` and `DIAL`/`VIEW tel:` resolve to the system app alone (`cmd package query-activities`). From the probe app, a `mailto:` with cc, subject and body, an `smsto:` with `sms_body`, a `tel:` and a `SEND` with a content-URI attachment each raised `compose.request` with those fields and the caller's package, the probe was back on top at once, and `compose.attachment` returned the attachment's bytes. Started for a result, the app waited behind the invisible activity; `compose.respond` `sent` gave it `RESULT_OK`, the back key `RESULT_CANCELED` plus `compose.cancel`.

- Camera and microphone: `dumpsys media.camera` lists a back and a front camera; opening either raises `camera.opened` with the stream size and closing it `camera.closed`, and `camera.image` decodes a JPEG. Frames don't reach the app with software rendering (Known limits). A probe app recording from `MIC` read silence (RMS 0, reads not blocked) with no stream, and a 440 Hz tone from `devicectl microphone` at half scale (RMS 11584, the expected 32767 × 0.5 / √2) while it played; `microphone.status` reported the stream.

- Always on: on a fresh volume `screen_off_timeout` is 2147483647, `stay_on_while_plugged_in` 7, `screensaver_enabled` 0 and `locksettings get-disabled` true; after power off and on the device is `Awake` with no keyguard. Every volume stream sits at its maximum (music 15/15, ring 7/7, …); volume down, mute and `cmd media_session volume --set 2` are undone within a second, and setting a 15 s timeout is put back to the maximum.

- Sensors: `dumpsys sensorservice` lists accelerometer, magnetic field, gyroscope, light, pressure, proximity and step counter plus the rotation, gravity and linear-acceleration sensors Android fuses from them; the probe app reads values set with `sensors.set` (a wrong value count is refused), and `sensors.active` reports each registration and its period. With `device.rotation` on `auto`, an accelerometer turned on its side rotates the display to 90° and back.
- Device settings: `dumpsys battery` shows level 15 unplugged after `device.battery`; `device.locale` and `device.time` set `ru-RU,en-US`, Europe/Berlin and 12-hour time; `device.theme` turns on night mode and SystemUI applies a VIBRANT `#FF5722` palette through fabricated overlays.
- UI tree: in the probe app `ui.find {role:"textbox", name:"Message"}` finds the field and `ui.act … setText` fills it in about 120 ms; in Chromium, on a local test page, the same calls find the email field and the "Войти" button by role and name (HTML ids as `id`), fill and click them, `ui.wait` sees the button's new text, and `ui.scrollTo` reaches item 150 of 200 in two scrolls. On a page of three product cards made of `<div>`s, `{role:"image", near:{text:"−30%"}}` ranks the discounted product's image first, `above:{text:"Миксер"}` the mixer's, `rightOf` an image finds the next column's price, and `ui.capture` returns the 311×311 image (64 px with `maxSize`); a first call 20 seconds after the client disconnected still finds page text, in 0.7 s. The marker service is in the enabled list only while that happens and is gone 15 seconds later; `ui.changed` arrives for window and content changes.

- Browser per display: the system app holds the browser role and is the only `VIEW https` handler besides Chromium; with Chromium open on display 0 and the probe app on displays 2 and 3, a link from each opens a Chromium window on its own display (display 0's stays), a second link on display 2 reuses its window, a link from the probe's application context lands on the probe's display, Back returns to the probe, a Custom Tab sits in the probe's task, and `display.remove` closes that display's window.
- NFC: `nfc.state` lists the probe app's HCE service with its AID; a portal reader's `nfc.transceive` of a SELECT for that AID reaches the service and returns its `PROBE` + `9000`. In the probe app's reader mode, a type 2 tag with a URI record and a type 4 tag with a text record read back as written (tech lists `NfcA,MifareUltralight,Ndef` and `IsoDep,NfcA,Ndef`), the app's write arrives as `nfc.tag.written`, and an ISO-DEP card from `devicectl card` answers the app's SELECT with the portal's response.
- Per-app routes: with a route on `127.0.0.1:7102` and Chromium on it, Chromium's connections to an IP literal on ports 80 and 443 reach a listener in the container's network namespace, which reads the original destination with `SO_ORIGINAL_DST`; Private DNS goes `off` while Chromium is steered, and `net.reset` puts everything back to direct.

- Installer, with the test packages of `make fixtures` (an app with density, language and ABI splits, uploaded through `devicectl install`): a plain APK, the base and three splits as separate files, an APKS, an XAPK and an APKM each install base, `config.arm64_v8a` and `config.xxhdpi` (the 32-bit ARM, x86_64, mdpi, `ru` and `de` splits are skipped on an `en-US` arm64 device, as `packages.info` explains); the XAPK's OBB lands in `Android/obb/app.popcan.fixture/` owned by the app's uid and `ext_obb_rw`. An upgrade installs; a lower `versionCode` fails as `downgrade` and installs with `downgrade:true`; another signing key fails as `signature`, a 32-bit-ARM-only APK and one with `minSdkVersion` 37 as `incompatible`, a split without its base as `invalid`, `replace:false` over an installed app as `conflict`, a file that isn't a ZIP is refused before the upload. The probe app installed this way holds its camera, microphone, location, activity and notification permissions. `packages.uninstall` removes apps the system app installed and apps installed with `adb`, keeps the data with `keepData` (a reinstall with the same key keeps it) and deletes that kept data when called again; `packages.list`, `packages.uploads` and `packages.discard` answer as documented.
- System packages: the fixture APKS (base, xxhdpi and arm64 splits, a native library) and the probe app staged with `-target system` boot from `/system/priv-app/user-<id>` with `SYSTEM` and `PRIVILEGED`, the extracted library in `lib/arm64`, and the probe's runtime permissions granted. An `adb install -r` over it shows as `updatedOnData`; `packages.system.remove` uninstalls that update, and the next boot leaves no package, data, store files or caches. Staging an XAPK with an OBB fails as `unsupported`, another signing key as `signature`. A store file changed by hand stops the boot with a message; `POPCAN_SYSTEM_PACKAGES=off` boots without them (Android drops their data), and removing the broken package then boots the rest.
- Signature override: the build patches `ComputerEngine.generatePackageInfo` in the image's `services.jar` (classes2.dex) and every guard passes. `pm list permissions` shows `FAKE_PACKAGE_SIGNATURE` defined by the system app as `signature|development`. On a default boot `/system/framework/services.jar` is the stock file and the probe app (with a test certificate in `fake-signature`) sees its real certificate; an install with all permissions granted doesn't keep the permission. After `signatures.set` with the probe and a restart, the patched jar is bound and the probe sees the test certificate through both `GET_SIGNATURES` and `GET_SIGNING_CERTIFICATES`, other apps (the system app) their real ones; `signatures.revoke` brings the real certificate back at once (after a force-stop), `signatures.grant` and a reinstall of the chosen probe the test one, and after `signatures.set {enabled:false}` and a restart the stock jar runs again. Boot time stayed about the same; system_server used about 70 MB more with the override on (no AOT code for the patched jar). Not tried with any third-party app.
- On 2026-12-05, same setup (`ro.adb.secure=1`, the boot script's key): `hello` carries version 1, the features `clipboard`, `isolation`, `screenshots`, `launchUri` and `uiWatchDisplays` and `image` `{version:"base-dev", android:"16", sdk:36}`, and adb connects with the key `scripts/boot.sh` installed.
- App isolation, with `nc` run as app uids 10123, 20123 (SDK sandbox), 99001 (isolated) and 1010123 (user 10): port 5555 at 127.0.0.1, 127.0.0.2, the `eth0` address and the Wi-Fi address, a route's listener port 7102, port 9000 set with `net.isolation.set` (on 127.0.0.1 and ::1) and port 22 on the `eth0` gateway are all refused with a reset, while a listener on 127.0.0.1:7777 answers; uids 0, 1000, 2000 and 65532 reach 5555, 7102 and 9000 (the gateway's port 22 times out for them, no listener there, rather than being reset). `net.isolation.state` lists `eth0`, `172.17.0.0/16` and ports 5555, 7102, 9000. `go test -tags it -run TestGuardKernel` passes in a container on the VM's kernel.
- Screenshots: `devicectl screenshot` of display 0 gives a 1080×2400 PNG, with `-format jpeg -quality 70 -max-side 720` a 324×720 JPEG; a Popcan display gives a 720×1280 JPEG; `maxSize` scales like `maxSide`; display 99 is `not_found`, `format:"gif"` `bad_params`. Displays created after one was removed get new names (`popcan-4` after `popcan-1..3`, not a second `popcan-3`).
- `display.launch` with `uri`: `https://example.com/` opens the display's Chromium window, `tel:` with `action` `DIAL` the system app's dialer activity, and a VIEW the router handles reports it with `chooser:false`; `geo:` and `content://settings/system` are `not_found` (no app handles them in this image), `nonsense` is `bad_params`.
- `ui.watch {display:2}` gives `ui.changed` only for display 2 while displays 0 and 5 change; adding 5 and removing 2 follow; with every display watched, three rounds of changes on displays 0, 2, 4 and 5 give per-display events (10 for the busy display 0, one each for the others) instead of one stream throttled across all.
- Clipboard: text the probe app copies (Russian included) comes back in `clipboard.get` (`source:"device"`) and as `clipboard.changed`; `clipboard.set` with HTML and `sensitive` round-trips with the probe app in the foreground; setting the same text twice gives one event, `clipboard.clear` an `{empty:true}` one. The system app holds `READ_CLIPBOARD_IN_BACKGROUND`.
- Renamed names: with `vendor.popcan.wifi*` the Wi-Fi script still runs and the device gets its Wi-Fi address (192.168.77.22).
Not verified here: internet from the device (in this VM's Docker network the device's Wi-Fi traffic doesn't get past Android's forward chain with or without the isolation table), `androidboot.popcan_bars=minimal` on a device, NFC on a device (Android's NFC stack against the simulated controller, tag reads and writes from apps, card APDUs, HCE through `nfc.reader`), passkeys in Chromium's WebAuthn, amd64 (built only in CI, same stages with x86_64 artifacts), Bluetooth (off on arm64, DECISIONS 11), GPU rendering, camera frames reaching an app (see Known limits).

## Known limits

- Bluetooth is off on arm64 (redroid's sim HAL there is an ASan build that crashes).
- Keys bound to biometric authentication (`CryptoObject`) don't work: the fake HALs' tokens are not signed for KeyMint.
- Platform and system app are signed with AOSP's public test keys.
- No hardware video encoders.
- An app that opens Chromium by package name skips the browser router: Chromium's plain window moves to that app's display.
- In the UI tree, a web checkbox named only by a wrapping `<label>` has no name (Chromium exposes no label for it); select it by `id` or by its label's text node.
- Camera frames need a gralloc that allocates YUV 4:2:0 and BLOB buffers. With software rendering (`androidboot.redroid_gpu_mode=guest`) redroid's `gralloc.redroid` allocates only RGBA and YV12, so an app opens a camera (and `camera.opened` is raised) but gets no frames and can't take a JPEG. Host GPU mode uses minigbm, which allocates both. Pointing guest mode's gralloc at a `vgem` render node instead broke SurfaceFlinger's EGL setup.
- Per-app routes steer only; the route and MITM listeners must come from a sidecar sharing the container's network namespace, and a route whose listener is missing refuses its apps' connections. Android caches DNS per network, so a direct app may get an answer resolved through another app's route.

## Versions

[`versions/16.yaml`](versions/16.yaml) pins everything the image embeds: the redroid base (by digest), the emulator system image, Chromium and its WebView, frida-server and Mesa, each with its checksums per architecture. `go run ./cmd/pins versions/16.yaml` checks the file (known keys only, digests and SHA-256 sums well-formed) and prints the build arguments; `make image` and CI use it, and `make test` fails on a malformed file. A bump changes the version and its checksums in one commit; the build verifies every download against them.

## Building

`make fixtures` builds the installer's test packages into `bin/fixtures` (never shipped). `make image` builds one platform (`PLATFORM=linux/arm64` by default) with the pins from `versions/16.yaml` (see [Versions](#versions)); build arguments `GPU=mesa` (amd64 Vulkan drivers), `NDK_TRANSLATION=on` (amd64 runs arm64 apps, Android SDK licence), `BLUETOOTH=on|off|auto`, `CAMERA=on|off`, `NFC=on|off`. The Android SDK tools run as `linux/amd64`, emulated on an arm64 builder.

## Licences

Apache-2.0 ([LICENSE](LICENSE)); third-party components and their licences are listed in [NOTICE](NOTICE), which the image carries in `/system/etc/popcan/`.
