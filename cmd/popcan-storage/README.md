# popcan-storage

Installed as `/vendor/bin/popcan-storage` (root, 0700) and started by init at `post-fs-data` with `CAP_SYS_ADMIN`, `CAP_SYS_PTRACE`, `CAP_DAC_READ_SEARCH` and `CAP_KILL`. Its input is the mount table, the folders of the shared storage and one request on a socket; it has no arguments and no property.

`vold` binds each clone's storage under user 0's (`/mnt/user/<n>/emulated/<n>` on `/mnt/user/0/emulated/<n>`) and user 0's under the clone's, so that every file is served by one FUSE daemon whoever opens it. It remembers one bind per volume, so with two clones it unmounts the wrong one of user 0's binds when a clone stops: the clone that still runs loses its own, and the one that stopped leaves its behind.

The helper sleeps in `poll` on `/proc/self/mountinfo`. The kernel reports each change once per open file, so the file is opened with `unix.Open`: `os.Open` would hand it to Go's own poller too, which could take the event. After each change of the table it

- unmounts a bind under user 0 whose file system is no longer the clone's own. It opens the bind first and compares the mount's id, so a bind that `vold` made in the meantime is never touched;
- binds a clone's storage under user 0 again when the clone runs and has user 0's storage but user 0 lacks the clone's.

## `@popcan.storage`

`system_server` connects before `vold` unmounts a stopping profile and sends one line, `<profile> <uid of the storage service>`. Only uid 1000 is admitted; anybody else, and a line that is not two numbers in range, gets no answer.

The helper looks which processes have files below `/storage/emulated/<profile>` open or mapped. A file is also recognised by the file system of the profile: when `vold` has taken a bind away meanwhile, an open file has lost the path. It answers `free` once the storage service has none. If the service still has some after 300 ms, the helper ends the apps that have files there, because the service holds a file as long as such an app does. It never ends a process below the app uids, the storage service or one without such a file. After 5 s it gives up and closes the connection without an answer (DECISIONS 143).

## `@popcan.saved`

The system app connects and is told which files on the shared storage of any user became whole. Only root and the uids that `internal/peer` admits get an answer. Each line is a JSON array of at most 250 of `{user, path, size, mtime}`, or `{user, path, from}` for a file that only got another name; the client answers each line with one byte once it has it. What nobody took is kept, the newest 5,000, and sent to the next client.

The helper watches every folder below `/data/media` with inotify, under the FUSE layer, so it sees what apps write by a path and through the media store alike. Hidden folders, `Android/data` and `Android/obb` are left out, and at most 20,000 folders are watched. A file is whole when it was closed after writing and has not changed for 2 s, or 300 ms after it got its final name. Empty files, hidden ones and names of unfinished downloads are not told. A file written again is told again, at most once a minute. When the kernel drops events, the helper looks at every folder once and tells what changed in the last minute.
