# prototest

An in-process fake of the device API for tests of code that uses [proto](..). `New(Default())` serves the control socket and the `@popcan.packages`, `@popcan.files`, `@popcan.screen` and `@popcan.logs` side sockets from a scripted `State`: displays, windows, a UI tree, apps, packages, notifications, network state, web pages, files, log lines, the clipboard, contacts visibility rules (`Visibility`) and a recorded screen stream.

- `Server.Dialer()` connects through `net.Pipe`; `Server.Serve(socket, conn)` serves any `net.Conn`, so a TCP listener works too.
- Built-in handlers answer like the device for the state they model, with the protocol's error codes (`not_found`, `bad_params`, `rejected`, `disabled`). `Handle` replaces or adds a method; `Call.After` runs something once the reply is sent, such as `Emit` of the event the device would raise.
- `Default()` is a booted device. Start one with `Hello.Ready` and `Device.Ready` false to test boot: calls the device holds until it is ready (`apps.*`, `packages.*`, `contacts.*`, `calendar.*`, `display.launch`) wait until `SetReady`, which sends `device.ready`, or fail with `not_ready` after `State.ReadyWait` (60 s when zero).
- `Update` changes the state, `Emit` raises an event on every connection, `Disconnect` drops them to test reconnects, `Calls` lists the methods called in order.
