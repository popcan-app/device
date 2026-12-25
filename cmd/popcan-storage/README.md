# popcan-storage

Installed as `/vendor/bin/popcan-storage` (root, 0700) and started by init at `post-fs-data` with `CAP_SYS_ADMIN` only. It takes no input but the mount table: no socket, no arguments, no property.

`vold` binds each clone's storage under user 0's (`/mnt/user/<n>/emulated/<n>` on `/mnt/user/0/emulated/<n>`) and user 0's under the clone's, so that every file is served by one FUSE daemon whoever opens it. It remembers one bind per volume, so with two clones it unmounts the wrong one of user 0's binds when a clone stops: the clone that still runs loses its own, and the one that stopped leaves its behind.

The helper sleeps in `poll` on `/proc/self/mountinfo`. The kernel reports each change once per open file, so the file is opened with `unix.Open`: `os.Open` would hand it to Go's own poller too, which could take the event. After each change of the table it

- unmounts a bind under user 0 whose file system is no longer the clone's own. It opens the bind first and compares the mount's id, so a bind that `vold` made in the meantime is never touched;
- binds a clone's storage under user 0 again when the clone runs and has user 0's storage but user 0 lacks the clone's.
