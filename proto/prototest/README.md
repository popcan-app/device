# prototest

An in-process fake of the device API for tests of code that uses [proto](..). `New(Default())` serves the control socket and the `@popcan.packages`, `@popcan.files`, `@popcan.screen`, `@popcan.logs` and `@popcan.audio` side sockets from a scripted `State`: displays, windows, a UI tree, apps, packages, notifications, network state, web pages, files, log lines, the clipboard, contacts visibility rules (`Visibility`, whose `created` count stays until `forgetCreated`) a recorded screen stream and a recorded sound stream (`AudioPCM` bytes, or `AudioPackets` sent as Opus frames 20 ms apart).

- `Server.Dialer()` connects through `net.Pipe`; `Server.Serve(socket, conn)` serves any `net.Conn`, so a TCP listener works too.
- Built-in handlers answer like the device for the state they model, with the protocol's error codes (`not_found`, `bad_params`, `rejected`, `disabled`). `Handle` replaces or adds a method; `Call.After` runs something once the reply is sent, such as `Emit` of the event the device would raise.
- `net.apps.set`, `net.dns.set` and `net.reset` change the network state and send `net.changed`: an app's `dns` is true only while DNS steering is on (`all`, or its own `dns:true`) and its route is `direct`, as on the device.
- `Default()` is a booted device. Start one with `Hello.Ready` and `Device.Ready` false to test boot: calls the device holds until it is ready (`apps.*`, `packages.*`, `contacts.*`, `calendar.*`, `display.launch`) wait until `SetReady`, which sends `device.ready`, or fail with `not_ready` after `State.ReadyWait` (60 s when zero).
- `Update` changes the state, `Emit` raises an event on every connection, `Disconnect` drops them to test reconnects, `Calls` lists the methods called in order.
