# peer

Who may talk to a vendor helper's abstract socket. `Allowed(uid, list)` admits root and the uid `/data/system/packages.list` gives `app.popcan.device`, nothing else; `Admit(conn, path)` reads the uid with SO_PEERCRED and the list with `ReadList` on every connection, so a reinstalled system app with a new uid is followed and a stale uid is refused.

- `PackageUID` reads one package's uid from a `packages.list` and refuses uids outside 10000–19999 (the list names apps of user 0), malformed lines and lists over 8 MiB.
- `ReadList` reads at most 8 MiB and fails on anything larger.

SELinux doesn't guard abstract sockets in this image, so this check is the only gate. Used by `cmd/popcan-net`, `cmd/popcan-data` and `cmd/popcan-web`.
