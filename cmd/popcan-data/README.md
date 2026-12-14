# popcan-data

Installed as `/vendor/bin/popcan-data` (root, 0755) and started by init at `post-fs-data` with only `SETUID`, `SETGID`, `KILL` and `DAC_READ_SEARCH`. It does for the system app what an app uid can't: read the device's logs, and read and replace another app's private data. The device protocol's `logs.*`, `appdata.*`, `@popcan.logs` and `@popcan.appdata` ([docs/PROTOCOL.md](../../docs/PROTOCOL.md#app-data)) are its public face; nothing else talks to it.

## Socket

Abstract `@popcan.data`. A connection is accepted only from uid 0 or the uid `/data/system/packages.list` gives `app.popcan.device`, read again for each connection (SO_PEERCRED); anything else is closed before a byte is read. At most 12 connections at once. One request per connection: a JSON line, then a JSON reply line, then, for the streaming operations, raw bytes.

| `op` | Request | Reply |
|---|---|---|
| `logs` | `{uids?, pid?, since?, max?=500, level?="V", tags?, buffers?=["main","system","crash"], follow?, tail?}` | `{ok, entries, truncated}`; with `follow`, `{ok}` and then one entry per line until either side closes |
| `databases` | `{package}` | `{ok, databases:[{path, size, mtime, wal}]}` |
| `query` | `{package, db, sql, maxRows?=500, maxBytes?=1 MiB, timeoutMs?=5000}` | `{ok, columns, rows, truncated, immutable?}` |
| `images` | `{package, since?=0, max?=2000}` | `{ok, images:[{path, size, mtime, probed, format?, width?, height?, offset?}], truncated}` |
| `image` | `{package, path, offset?=0}` | `{ok, path, size, data}` (`data` base64) |
| `export` | `{package, user?=0, parts?=["data","user_de","keystore"], cache?=false}` | `{ok}`, then a tar stream until EOF |
| `import` | `{package, user?=0, parts?, size}` | `{ok}`; then it reads exactly `size` bytes of tar and replies `{ok, entries, bytes, skipped}` |
| `clone` | `{package, user?=0, toUser, parts?=["data","user_de","keystore"], cache?=false}` | `{ok, entries, bytes, skipped}` |
| `list` | `{package, user?=0, part?="data", path?="/", offset?=0, limit?=500}` | `{ok, part, path, entries, total}` |
| `stat` | `{package, user?=0, part?="data", path}` | `{ok, part, path, type, size, mtime}` |
| `mkdir` | `{package, user?=0, part?="data", path}` | `{ok, part, path, created}` |
| `move` | `{package, user?=0, part?="data", from, to, overwrite?=false}` | `{ok, part, from, to}` |
| `delete` | `{package, user?=0, part?="data", path, recursive?=false}` | `{ok, part, path, deleted}` |
| `read` | `{package, user?=0, part?="data", path, offset?=0, size?}` | `{ok, part, path, size, total, offset}` then `size` bytes |
| `write` | `{package, user?=0, part?="data", path, size, offset?, mkdirs?=true}` | `{ok}`; then it reads `size` bytes and replies `{ok, part, path, size, total, sha256}` |
| `freeze` | `{package, user?=0, frozen?=false}` | `{ok, pids:[int]}` |
| `mcs_standby` | `{user, watch}` | `{ok, watching:bool}` |
| `mcs_events` | `{}` | `{ok}`, then one `{ok, user, package}` line per wake event |

Errors are `{ok:false, error:{code, message}}` with the protocol's codes (`bad_params`, `not_found`, `rejected`, `timeout`, `invalid`, `unsupported`, `internal`).

## How it keeps to its job

- The package is looked up in `packages.list`: a well-formed name of an app of user 0 (uid 10000 to 19999), never a path, never the system app; when `user` (0 to 999) is named, its UID is `user*100000 + appId`. Its directories are fixed per user: `/data/user/<user>/<package>`, `/data/user_de/<user>/<package>`, `/data/media/<user>/Android/data/<package>`, `/data/media/<user>/Android/obb/<package>`. For `clone`, two separate per-user workers pipe an export from `user` directly into an import for `toUser`. When `keystore` is in `parts`, the root parent exports and restores `/data/misc/keystore/persistent.sqlite` client key entries (`domain=0`, `key_type=0`, remapped `namespace=uid`) inside `keystore/keys.json` atomically.
- Everything that touches app files runs in a child (`popcan-data worker`) that is the app: its uid, gid and cache group, no capabilities, and `media_rw`, `ext_data_rw`, `ext_obb_rw` and `everybody` only when working on `external` or `obb` parts. A symlink or a hard link the app planted leads nowhere the app couldn't already go, and restored files belong to the app as if it had written them. The worker makes itself non-dumpable before it reads its job, so a process of the app (or of another package sharing its uid) can't ptrace it and borrow those extra groups.
- The worker still walks directories by file descriptor with `O_NOFOLLOW` on every component. Archive entries must start with a part being restored, may not hold `..`, empty or absolute components or NUL, at most 64 levels and 500000 entries; symlinks are restored as symlinks and never followed, a path through one is refused, hard links, devices and FIFOs are skipped. A restore first empties each part it restores. Ownership comes from the app; modes from the archive without set-uid; group ids are mapped to the app's own (cache groups to its cache group, `ext_data_rw`/`ext_obb_rw` kept).
- `images` walks `data/cache`, `data/app_webview` and `data/files` by file descriptor with `O_NOFOLLOW` (8 levels, 20000 entries, files of 64 B to 16 MiB), reads the first 8 KiB of files changed since `since` for a PNG, JPEG, GIF or WebP signature and the picture's size, and lists the newest `max` (at most 5000). `image` opens one file under those directories the same way and returns at most 6 MiB from `offset` (at most 8 KiB), only when the bytes there start with a picture's signature. Neither stops the app.
- `cache/` and `code_cache/` are exported as empty directories unless `cache` is set.
- Queries run `/system/bin/sqlite3 -safe -readonly` as the app, with `PRAGMA query_only`, no dot commands, the SQL passed with a leading space so sqlite3 never reads it as an option, a timeout and caps on rows and bytes. A WAL database whose `-shm` file is missing can't be opened read-only, and one the app locked exclusively can't be read; then the main file is read with `immutable=1`, which ignores what only the WAL holds, and the reply says `immutable`.
- Logs come from `logcat -B` run as the `log` user; entries are decoded from logd's binary records and filtered by uid and pid in logd, by level, tag and time here.
- On a kernel with SELinux, restored directories are relabelled with `restorecon -RF`; this image runs without it.
- `freeze` writes `1` or `0` to `cgroup.freeze` across live `pid_*` cgroups under `/sys/fs/cgroup/apps/uid_<uid>` (and `/sys/fs/cgroup/uid_<uid>`) directly as `root`, because Binder freeze is unavailable on stock `binder_linux`.
- `mcs_standby` spawns a non-dumpable `popcan-data mcs-worker` child under the stopped clone's `com.google.android.gms` UID and `inet` group so `popcan-net` steers its TLS session (`mtalk.google.com:5228`) over that clone's route. It reads `files/popcan_mcs.json` with `O_NOFOLLOW`, holds the idle MCS heartbeat without acking app messages, closes on incoming push, and emits `mcs_events` so `Profiles` wakes the clone before microG reconnects and delivers the pending message.

## Tests

`go test ./cmd/popcan-data` (any OS): round trips of export and import, refused escapes (`..`, absolute names, other parts, writes through planted symlinks), the group mapping, the worker's groups per operation, the peer rule, logd record decoding and filters, `logcat` arguments, sqlite3 output parsing, request validation, and the image listing and reads (`images_test.go`, `FuzzProbeImage`).

Linux only (`main_other.go` exits).
