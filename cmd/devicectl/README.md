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

Answering an NFC card's APDUs (PROTOCOL.md, NFC):

```sh
echo '{"00A4040007A0000000041010": "6F098407A00000000410109000", "": "6A82"}' > apdus.json
devicectl card -uid 08112233 apdus.json
```

- `card` holds an ISO-DEP card to the phone with `nfc.card` and answers each `nfc.apdu` with the response whose command prefix (hex) matches longest, `6A82` when none does; it prints each exchange and exits when the card is removed.
