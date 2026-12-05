# prototest

An in-process fake of the device API for tests of code that uses [proto](..). `New(Default())` serves the control socket and the `@popcan.packages`, `@popcan.files`, `@popcan.screen` and `@popcan.logs` side sockets from a scripted `State`: displays, windows, a UI tree, apps, packages, notifications, network state, web pages, files, log lines, the clipboard and a recorded screen stream.

- `Server.Dialer()` connects through `net.Pipe`; `Server.Serve(socket, conn)` serves any `net.Conn`, so a TCP listener works too.
- Built-in handlers answer like the device for the state they model, with the protocol's error codes (`not_found`, `bad_params`, `rejected`, `disabled`). `Handle` replaces or adds a method; `Call.After` runs something once the reply is sent, such as `Emit` of the event the device would raise.
- `Update` changes the state, `Emit` raises an event on every connection, `Disconnect` drops them to test reconnects, `Calls` lists the methods called in order.
