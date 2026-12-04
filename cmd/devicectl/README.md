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
