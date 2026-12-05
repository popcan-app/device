# devicectl

A reference client of the control protocol ([docs/PROTOCOL.md](../../docs/PROTOCOL.md)) for tests and debugging.

```sh
adb forward tcp:7100 localabstract:popcan.device
devicectl call ime.commit '{"text":"привет"}'
devicectl -timeout 60s wait biometric.prompt
devicectl call biometric.respond '{"result":"match"}'
devicectl events
```

- It waits for the server's `hello` event before sending anything and fails when the first line is not one.
- `call` sends one request with id 1, prints the reply and exits non-zero when `ok` is false; events that arrive first are skipped.
- `wait` prints the first event of that name; `events` prints every line until the connection closes.
- Every read has the `-timeout` deadline (30 s), except `events`. Lines up to 16 MiB are read.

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
```

- `install` checks locally that each file is a ZIP holding an APK and that several files are all APKs, uploads each over `-packages` (127.0.0.1:7103) as `devicectl-<n>-<file name>`, compares the device's SHA-256 with its own, calls `packages.install` and prints progress to stderr until `packages.installed` or `packages.failed`; it waits at least 10 minutes for each event.
- `-splits all` installs every APK of a bundle; `-grant=false`, `-replace=false` and `-downgrade` map to the call's options.
- `-target system` stages a system package instead (PROTOCOL.md, System packages); list and remove them with `devicectl call packages.system.list` and `devicectl call packages.system.remove '{"package":"..."}'`.
- `uninstall` calls `packages.uninstall` and prints the result.

Answering an NFC card's APDUs (PROTOCOL.md, NFC):

```sh
echo '{"00A4040007A0000000041010": "6F098407A00000000410109000", "": "6A82"}' > apdus.json
devicectl card -uid 08112233 apdus.json
```

- `card` holds an ISO-DEP card to the phone with `nfc.card` and answers each `nfc.apdu` with the response whose command prefix (hex) matches longest, `6A82` when none does; it prints each exchange and exits when the card is removed.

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
