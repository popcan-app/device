# proto

Go client for the device API in [docs/PROTOCOL.md](../docs/PROTOCOL.md): the control socket `@popcan.device` and the binary side sockets.

```go
c, err := proto.Dial(ctx, proto.AbstractDialer{}, proto.Options{})
defer c.Close()
m, err := c.UiFind(ctx, proto.UIFind{Selector: proto.Selector{Text: "OK"}})
sub := c.Subscribe(64, "net.*", proto.EventClipboardChanged)
```

What it guarantees:

- `Dial` returns only after a `hello` whose `protocol` is `popcan.device` and whose `version` is 1 (`ErrVersion` otherwise); `Hello.Require` checks feature flags.
- `Client.WaitReady` returns once the device has finished booting (`Hello.Ready`, `DeviceState.Ready` or the `device.ready` event; at once on a device without the `ready` feature). Calls that need a booted device are held by the device until then anyway (up to 60 s, then `not_ready`); waiting first keeps them from holding the calls behind them on a connection.
- Every method in the protocol's tables has a typed request, a typed reply and a method on `API`; `Raw` reaches anything else. `doc_test.go` parses the tables in `docs/PROTOCOL.md` and fails when a method, event or socket is missing on either side.
- A `Client` keeps a pool of connections (`Options.Conns`, 2 by default, 16 at most). Calls go to the least busy connection; `Client.Lane(key)` pins calls to one connection, so calls on a lane are sent in order (one lane per display for parallel `wait:false` input). Lost connections are redialled with backoff (`Options.Backoff`) and a new `hello`; calls wait for a connection until their context ends, and a call that never reached a connection that dropped is sent on another.
- Events come from one connection and fan out through `Subscribe`, by exact name or a `prefix.*` pattern. A slow subscriber loses events (`Subscription.Dropped`), never blocks the others.
- Calls without a deadline get `Options.CallTimeout` (30 s), and long device-side waits (`wait`, `timeoutMs`) extend it. Device errors are `*Error` with the protocol's code (`IsCode`, `errors.Is`). A `rejected` touch may carry `Obscured` (feature `inputSettle`), what covered the point, its strings cut to 128 bytes (the device sends at most 128 UTF-16 characters); a malformed value is dropped, never a protocol error.
- Lines over `ConnOptions.MaxLine` and malformed messages close the connection with `ErrProtocol`/`ErrTooLarge`; `FuzzDecode` covers the decoder.
- Side sockets are plain `io.Reader`/`io.Writer`: `Upload` (`@popcan.packages`), `OpenScreen`, `ReadFile`/`WriteFile`, `FollowLogs`, `ExportAppData`/`ImportAppData`, `OpenCameraFeed`, `OpenMicrophone`, `OpenAudio` (`@popcan.audio`: PCM through `Read`, Opus packets with their `pts` through `NextPacket`), `ExportPackage` (an installed app's APKs from `@popcan.packages`: `Next` gives each file and a reader of exactly its bytes, reading what the caller skipped, and `io.EOF` only after the device's SHA-256 of every file matched; file names outside `[A-Za-z0-9._-]`, sizes that don't add up and more than 512 files are `ErrProtocol`). Uploads and writes check the device's size and SHA-256.
- A `Dialer` maps a socket name to a connection: `AbstractDialer` dials `@name` in the caller's network namespace, `TCPDialer` maps names to forwarded ports, `DialerFunc` anything else. `PeerDialer` wraps one and refuses a unix socket whose server isn't the given uid (SO_PEERCRED, Linux only; `ErrPeer`); pin `Hello.UID`, the system app's uid, on a fresh device and dial every socket through it afterwards.

[prototest](prototest) is an in-process fake device for tests, [identity](identity) the `POPCAN_*` settings and their validators.
