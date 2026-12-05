# devicectl

A reference client of the control protocol ([docs/PROTOCOL.md](../../docs/PROTOCOL.md)) for tests and debugging, built on the Go package [proto](../../proto/README.md): the framing, `hello` check, error codes and side-socket handshakes are the package's.

```sh
adb forward tcp:7100 localabstract:popcan.device
devicectl call ime.commit '{"text":"привет"}'
devicectl -timeout 60s wait biometric.prompt
devicectl call biometric.respond '{"result":"match"}'
devicectl events
```

- It waits for the server's `hello` event before sending anything and fails when the first line is not one or names another protocol or version.
- `call` sends one request, prints the reply (`{"id":1,"ok":…}`) and exits non-zero when `ok` is false; events that arrive first are skipped.
- `wait` prints the first event of that name; `events` prints every line until the connection closes.
- Every read has the `-timeout` deadline (30 s), except `events`. Lines up to 16 MiB are read.
- `-addr @popcan.device` (any `@name`) connects to an abstract socket directly, from a process in the device's network namespace such as a sidecar (`docker run --network container:<android>`); otherwise `-addr` is a forwarded TCP port.
- `-peer-uid n` (with `-addr @name`) refuses a socket whose server isn't uid `n`, checked with SO_PEERCRED before any byte is sent: pin the system app's uid from `hello`'s `uid` on a fresh device, so an app that takes a socket name over while the system app restarts gets nothing.
- `hello` prints the server's `hello` data (protocol, version, features, image version, the system app's uid, whether the device is `ready`) and exits. Right after boot, `devicectl -timeout 90s wait device.ready` waits for readiness when `hello` says `"ready":false`.

Screenshots (PROTOCOL.md, Virtual displays and input):

```sh
devicectl screenshot screen.png
devicectl screenshot -display 2 -format jpeg -quality 70 -max-side 720 display2.jpg
```

- `screenshot` calls `display.screenshot` for `-display` (0, the main screen, by default) and writes the decoded image; `-quality` and `-max-side` are sent only when set, so the device's defaults apply otherwise.

Feeding the camera and the microphone (PROTOCOL.md, Camera and microphone):

```sh
adb forward tcp:7101 localabstract:popcan.camera.feed
devicectl -addr 127.0.0.1:7101 camera -camera front -fps 2 a.jpg b.png
adb forward tcp:7102 localabstract:popcan.microphone
devicectl -addr 127.0.0.1:7102 microphone -tone 440 -duration 30s
devicectl -addr 127.0.0.1:7102 microphone -channels 2 speech-48k-stereo.s16le
```

- `camera` sends the images in turn at `-fps`, as JPEG frames, until interrupted or `-duration` passes.
- `microphone` plays raw 48 kHz signed 16-bit little-endian PCM from a file, or a sine tone, at real-time pace.

Installing and removing apps (PROTOCOL.md, Packages):

```sh
adb forward tcp:7103 localabstract:popcan.packages
devicectl install game.xapk
devicectl install -splits all -downgrade base.apk split_config.arm64_v8a.apk
devicectl uninstall -keep-data com.example.game
devicectl -addr 127.0.0.1:7103 export com.example.game game-apks
```

- `install` checks locally that each file is a ZIP holding an APK and that several files are all APKs, uploads each over `-packages` (127.0.0.1:7103) as `devicectl-<n>-<file name>`, compares the device's SHA-256 with its own, calls `packages.install` and prints progress to stderr until `packages.installed` or `packages.failed`; it waits at least 10 minutes for each event.
- `-splits all` installs every APK of a bundle; `-grant=false`, `-replace=false` and `-downgrade` map to the call's options.
- `-target system` stages a system package instead (PROTOCOL.md, System packages); list and remove them with `devicectl call packages.system.list` and `devicectl call packages.system.remove '{"package":"..."}'`.
- `uninstall` calls `packages.uninstall` and prints the result.
- `export` writes an installed app's APKs (`base.apk`, `split_<split>.apk`) into the directory over `-addr`'s upload socket, checks each file's SHA-256 against the device's and prints the `PackageExport` header; `devicectl install game-apks/*.apk` installs them again.

Answering an NFC card's APDUs (PROTOCOL.md, NFC):

```sh
echo '{"00A4040007A0000000041010": "6F098407A00000000410109000", "": "6A82"}' > apdus.json
devicectl card -uid 08112233 apdus.json
```

- `card` holds an ISO-DEP card to the phone with `nfc.card` and answers each `nfc.apdu` with the response whose command prefix (hex) matches longest, `6A82` when none does; it prints each exchange and exits when the card is removed.

Screens, sound, shared storage, logs and app data (PROTOCOL.md, Screen streams, Sound output, Shared storage, Logs, App data). Inside the device's network namespace as root (a sidecar), `-addr @name` dials the abstract socket directly; through adb, forward it first:

```sh
devicectl -addr @popcan.screen screen -display 0 -max-size 1280 -duration 10s screen.h264
devicectl -addr @popcan.audio audio -duration 10s sound.ogg
devicectl -addr @popcan.audio audio -rate 16000 -channels 1 -duration 10s sound.wav
devicectl -addr @popcan.files push a.jpg /DCIM/a.jpg
devicectl -addr @popcan.files pull /DCIM/a.jpg copy.jpg
devicectl -addr @popcan.logs logs -package com.example.app -level W -tail 100
devicectl -addr @popcan.appdata appdata export com.example.app app.tar
devicectl -addr @popcan.appdata appdata import -parts data com.example.app app.tar
devicectl -addr @popcan.device call appdata.query '{"package":"com.example.app","db":"app.db","sql":"select * from t"}'
```

- `screen` writes the Annex B stream after the JSON header (printed to stderr) into the file until `-duration`, asking for a keyframe every `-keyframe-every` if set; `ffprobe`/`ffmpeg` read it as raw H.264.
- `audio` records `@popcan.audio` until `-duration`: Opus into an Ogg Opus file for `.ogg` and `.opus`, PCM into a WAV file for `.wav` and raw s16le otherwise (`-format` overrides the guess); `-rate`, `-channels` and `-bitrate` go into the request, the JSON header is printed to stderr.
- `push` and `pull` copy one file and print `{size, sha256}`, the device's for `push` and their own for `pull`.
- `logs` follows the log, one JSON entry per line, until interrupted.
- `appdata export` writes the tar the device sends, `import` uploads one; `-parts` and `-cache` map to the header's fields.

Reading web pages (PROTOCOL.md, Web content):

```sh
devicectl web pages -display 2
devicectl web markdown chrome_devtools_remote/04225E53F9B5A878B8FAF19501468EF7
devicectl web links -max-bytes 65536 webview_devtools_remote_2420/B1720AF3F50139ED89543627ECBB6B00
devicectl call web.forms '{"page":"chrome_devtools_remote/04225E53F9B5A878B8FAF19501468EF7"}'
```

- `web pages` prints a table of `web.pages` (display, kind, package, page id, URL); `-display` keeps one display.
- `web html-clean|markdown|text|links|images <page>` calls `web.snapshot` and prints the content as is, or the links and images as indented JSON; `-main=false` keeps navigation, headers and footers in Markdown and text, `-max-bytes` sets `maxBytes`.
- Everything else (`web.dom`, `web.cookies`, `web.storage`, `web.eval.enable`, …) goes through `call`.
