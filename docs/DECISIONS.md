# Decisions

Numbered, dated, never edited once pushed: a change of mind is a new entry that supersedes the old one.

## 1. Start from holtdroid-redroid, Android 16 only (2026-12-04)

The repository starts from `holtdroid/holtdroid-redroid` at `origin/main` (`git archive`), keeping what Popcan needs: adbd as root, Codec2 software encoders, the camera HAL, the unprivileged init wrapper and capability trimming, the kernel-compat shims for Android 16 on mainline kernels, the userfaultfd GC, sysconfig exclusions and the static overlays. Only Android 16 is built, from redroid's `16.0.0_64only` base for both `linux/amd64` and `linux/arm64`: one base, no 32-bit ABIs, one set of guards to keep true. The amd64 build uses the 64-bit-only base too, so Google Chrome's 32-bit x86 browser process cannot run there; Popcan ships Chromium instead.

## 2. The repository is `device`, the image `ghcr.io/popcan-app/device:16` (2026-12-04)

The maintainer renamed the planned `redroid` repository to `device`: it holds the Popcan system app, HALs, the keyboard and the control protocol, not only redroid patches. Tags: `:16`, `:16-<commit sha>` and `:latest` from `main`.

## 3. Names holtdroid's agent and Molo use stay (2026-12-04)

Everything that is ours is renamed popcan (init, overlays, scripts, libraries, packages), except the names other components already rely on: the boot argument `androidboot.holtdroid_bars=minimal` (Molo's provider passes it), the camera feed socket `@holtdroid-camera` and the properties `vendor.holtdroid.wifi` and `vendor.holtdroid.wifi.join` (holtdroid's agent waits on them). Renaming them would break Molo with no gain; they move when holtdroid's agent and Molo move together.

## 4. Removed system apps are pruned before `FROM scratch` (2026-12-04)

redroid's arm64 base is one 699 MB layer; deleting files in a later layer would not shrink the download. The `prune` stage copies the assembled root file system, deletes the system apps Popcan replaces or does not use (`build/prune/prune.sh`, which fails when an entry disappears upstream), diffs `getcap -r` before and after so file capabilities provably survive, checks every directory stays enterable, and the final stage is `FROM scratch` with the pruned tree, `ENTRYPOINT` and `CMD`. Removed: Launcher3QuickStep, LatinIME, Browser2, Calendar, Music, QuickSearchBox, PhotoTable, BasicDreams, BookmarkProvider, EasterEgg, PrintRecommendationService, Traceur, BuiltInPrintService, DeviceAsWebcam, DeviceDiagnostics, DynamicSystemInstallationService, LiveWallpapersPicker, ManagedProvisioning, MtpService, MusicFX, AccessibilityMenu, Provision, WallpaperCropper, and the WebView's prebuilt `oat` and `lib` directories.

## 5. One system app for home, recents, keyboard and the control socket (2026-12-04)

`app.popcan.device` is the HOME activity (an empty, wallpapered screen; the portal draws its own home over it), the recents provider (`config_recentsComponentName` points at its `RecentsActivity`, and a `QuickstepService` answers SystemUI's overview binding so the recents button and gesture work without Launcher3), the input method and the `@popcan.device` socket server. One persistent process instead of four keeps memory and boot time down and gives the protocol one place to live. It is written in Java against `android.jar` plus compile-only stubs of the hidden biometric APIs and built with the SDK's tools, no Gradle.

## 6. The system app is signed with AOSP's platform test key (2026-12-04)

redroid signs its platform with the public AOSP test keys (framework-res's signer is `c8a2e9bc…`, the `platform.x509.pem` of `android-16.0.0_r1`). Face enrolment and status need `USE_BIOMETRIC_INTERNAL` and `MANAGE_BIOMETRIC`, which are signature permissions a privileged allowlist cannot grant. The build downloads `platform.pk8` and `platform.x509.pem` from AOSP pinned by SHA-256, checks that framework-res is signed with that certificate (the build fails if redroid ever changes keys) and signs the app with it. This adds no exposure: the key is public, so anyone could already sign a platform app for redroid; re-signing the whole platform with private keys is QUESTIONS 3.

## 7. Fake biometric HALs that wait for an answer (2026-12-04)

`android.hardware.biometrics.fingerprint` and `android.hardware.biometrics.face` (AIDL, `IFingerprint`/`IFace` default instances) are small NDK services in `build/biometrics`. Enrolment finishes at once and templates persist under `/data/vendor/popcan_biometrics`, so the framework's enumerate and cleanup keep them. Authentication and detection are forwarded over an internal socket to the system app, which raises `biometric.prompt` on the control protocol and waits for `biometric.respond`. `match` authenticates with the first enrolled template; `no_match` reports a rejection and keeps the operation open, as a real sensor does. Both sensors are declared STRONG. The hardware auth token carries a zero MAC, since nothing shares a key with KeyMint here: authentication without a `CryptoObject` works, keys bound to biometric authentication do not (QUESTIONS 4).

## 8. The keyboard takes no space unless asked to (2026-12-04)

The input method reports an input view of height 0 and zero content insets by default, so apps keep their full height when the portal types. `ime.setInset` reserves an empty area of a given height (kept across restarts) for clients on a phone that show their own keyboard. Text, composing, deletion, selection, key events and editor actions arrive through the protocol; editor info goes out as `ime.start`. Any locale works because the keyboard never interprets keys: it commits what it is given. The app enables itself and becomes the default input method when none is set, since an input method without subtypes is not picked by the framework on its own.

## 9. Simulated Wi-Fi through mac80211_hwsim, no extra privileges (2026-12-04)

Kept from holtdroid-redroid: with `mac80211_hwsim` loaded on the host (`radios=0`), the image creates two radios in its own network namespace, moves one into a private router namespace with hostapd and dnsmasq, and joins it at boot. It needs `NET_ADMIN` and `SYS_ADMIN`, both already in Android's capability list, and no device, sysctl or host change beyond the module. `virt_wifi` was rejected because its SSID is fixed in the kernel module (`VirtWifi`); without any module Android has no nl80211 interface and the uplink appears as Ethernet (`eth1`). The default SSID is `FizzBuzz` (a soda can's fizz; neutral), set with `POPCAN_WIFI_SSID`.

## 10. Device identity is applied by popcan-init before Android's init (2026-12-04)

`POPCAN_*` environment variables or `popcan.*` boot arguments (arguments win) set manufacturer, brand, model, device, product, board, device name, build id, incremental, type, tags, user, host, fingerprint, serial and the Wi-Fi and Bluetooth MAC addresses. popcan-init validates them (no line breaks, codenames limited to `[A-Za-z0-9._-]`, MACs in `aa:bb:cc:dd:ee:ff` form), appends the `ro.*` values to a copy of `/system/product/etc/build.prop`, which init loads last, and binds the copy over the original for this boot only. The defaults are neutral (`Popcan One` by `Popcan`, `user`, `release-keys`) and contain none of `redroid`, `userdebug`, `test-keys` or `sdk`. `ro.debuggable=1` stays, because adbd as root needs it.

## 11. Bluetooth is off on arm64 by default (2026-12-04)

redroid's arm64 base ships an AddressSanitizer build of the Bluetooth sim HAL that traps in its `prctl` interceptor (SIGILL) as soon as the stack starts, and the Bluetooth app then crash-loops. `BLUETOOTH=auto` (the default) keeps Bluetooth on amd64 and removes the `android.hardware.bluetooth` feature on arm64, so the stack never starts there. `BLUETOOTH=on|off` overrides it.

## 12. Replies from the container's address use the main table (2026-12-04)

The uplink Android uses is the simulated Wi-Fi, so netd's policy routing sent replies from the container's `eth0` address (adb on a published port) out through the Wi-Fi router, and the connection never completed. A rule at priority 9502 routes traffic from `eth0`'s addresses through the main table; apps still use the Wi-Fi network.

## 13. CI: both architectures on amd64 runners, a registry cache per architecture (2026-12-04)

The Android SDK, NDK and build tools exist only for x86_64, so the heavy stages (camera and biometric HALs, the system app, overlays) are `linux/amd64` stages; on an arm64 runner they would be emulated. Both architectures therefore build on `ubuntu-24.04`, in parallel, and the arm64 job emulates only the few target-platform steps (Alpine's `apk add`) with QEMU; this also avoids arm64 runners, which private repositories do not get for free. Each job pushes by digest and caches to `ghcr.io/popcan-app/device:cache-16-amd64` or `:cache-16-arm64` (one shared `cache-16` ref would be overwritten by whichever job finished last); pull requests read the cache and push nothing. A build job first deletes the runner's preinstalled toolchains (Android SDK, .NET, GHC, the tool cache), since the SDK, Chromium and redroid layers do not fit the runner's free disk otherwise. A release job merges the digests into `:16`, `:16-<sha>` and `:latest`. While the repository is private, cosign signing and the provenance attestation are skipped: keyless signing writes the image digest and repository name to the public Rekor log, and attestations for private repositories need GitHub Enterprise; both switch on by themselves when the repository becomes public. CI checks formula out with a read-only deploy key (`FORMULA_DEPLOY_KEY`, added with the maintainer's approval) and runs `formula check`.

## 14. Licences in the image (2026-12-04)

`NOTICE` lists every third-party component with its licence and is copied with `LICENSE` to `/system/etc/popcan/`; Android's own notices stay in `/system/etc/NOTICE.xml.gz`. `ndk_translation` (Android SDK licence) is off by default; Mesa is opt-in with `GPU=mesa` (amd64).

## 15. Settings and Contacts hidden, contacts and calendar synced by the portal (2026-12-04)

The maintainer asked to hide Settings, Contacts and Calendar and let the portal sync the system contacts and calendar instead. Calendar's app was already pruned. Settings and Contacts stay installed: apps open their screens through public intents (app details, overlay permission, unknown sources, `ConfirmDeviceCredentialActivity`, contact pickers), and a missing handler crashes the caller. The system app disables Settings' launcher alias `com.android.settings.Settings` and leaves Contacts out of `apps.list`; Contacts' launcher filter sits on `PeopleActivity`, which also serves the pickers, so it is not disabled. The sync runs over `@popcan.device` (PROTOCOL "Contacts and calendar sync"): one local account, `Popcan` / `app.popcan.device`, with an authenticator and no-op sync adapters so the providers treat the system app as its sync adapter; the portal pushes with its own ids and etags and pulls the rows apps marked dirty, acked with a local version so a concurrent edit is never lost. The runtime permissions come from `/system/etc/default-permissions` (granted on the first boot of a data volume and after a fingerprint change), which a priv-app needs for dangerous permissions.

## 16. Passkeys: the portal is the authenticator (2026-12-04)

The maintainer asked for passkeys that come from the portal. The private keys stay in the portal: the device gets only metadata (`passkeys.sync`) and asks the portal to sign each registration or assertion over `@popcan.device`, the way biometric prompts are answered. Copying keys onto the device would put them in every data volume and snapshot and leave the portal unaware of each use; asking per request costs a round trip the user makes anyway, since the portal shows its own confirmation. The system app is a system credential provider (the `android.service.credentials.system.CredentialProviderService` action with `PROVIDE_DEFAULT_ENABLED_CREDENTIAL_SERVICE`), which Credential Manager enables without the user picking a provider in Settings, now hidden. androidx.credentials is not used (no Gradle, DECISIONS 6); the entries are built as the same slices androidx builds, which the system sheet parses. Browsers reach it only when they use Credential Manager for WebAuthn and, to pass their own origin, hold `CREDENTIAL_MANAGER_SET_ORIGIN`.

## 17. Notifications go to the portal, the shade is off (2026-12-04)

The maintainer asked for notifications in the portal, with their actions, instead of on the device. The system app grants itself notification listener access (`MANAGE_NOTIFICATION_LISTENERS`, a signature permission it holds through the platform key), forwards every post and removal over `@popcan.device` and performs taps, actions, inline replies, dismissals and snoozes as the shade would, sending pending intents with background activity starts allowed. Hiding uses `StatusBarManager.disable` (notification icons, alerts) and `disable2` (the shade), which SystemUI honours while the caller's process lives; the system app is persistent and applies it at every start. Cancelling notifications after forwarding was rejected: it is visible to apps, loses ongoing and foreground-service notifications and breaks their updates. `hideOnDevice: false` brings the shade back, for portals that still want it.

## 18. Root certificates are added at boot from `POPCAN_CA_CERTS` (2026-12-04)

The maintainer asked for runtime root CAs without the "network may be monitored" notification. Android 16 reads system CAs from the conscrypt APEX, which is read-only and signed, so the image cannot ship them and an operator cannot add them later the usual way. popcan-init validates the PEM (CA certificates only, nothing trailing) and stages files named by OpenSSL's old subject hash; a vendor `post-fs-data` script, which runs after apexd activated the APEX and before zygote, copies both store directories, adds the certificates and binds the copies over the originals for this boot. That covers every app using the platform trust manager, but not Chromium: since M110 it uses the Chrome Root Store plus user-added roots only. So the script also writes them to user 0's `cacerts-added`, keeping a list of the files it owns so a removed certificate disappears at the next boot, and the system app approves each alias with `DevicePolicyManager.approveCaCert` (MANAGE_USERS, held through the platform key). The notification is posted only for user CAs not yet approved. Installing into the store at build time or remounting the APEX writable were rejected: the first fixes the CAs per image, the second changes the image at run time.

## 19. Virtual displays and input injection in the system app (2026-12-04)

The maintainer asked to drive several apps at once. adb's `input` command targets one display at a time and shares one shell; the system app instead creates trusted virtual displays with their own focus (`OWN_FOCUS`, `ADD_TRUSTED_DISPLAY`), launches activities on them with `ActivityOptions.setLaunchDisplayId` and injects motion and key events with `InputManager.injectInputEvent` (INJECT_EVENTS, a signature permission), each display on its own thread so gestures overlap. Each display renders into an `ImageReader` the system app owns, which gives screenshots without a second capture path. Streaming a virtual display to the portal is not done here: scrcpy can already capture any display id, so holtdroid's agent can stream them as it streams the main screen.
