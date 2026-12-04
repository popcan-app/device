# frida-relay (`pcinstrd`)

Installed as `/vendor/bin/pcinstrd` and started by init once boot completes. It starts frida-server (`/system/bin/pcinstr`) in a new network namespace, listening on a random abstract socket there, and relays:

- connections to `/dev/socket/pcinstr/control` (owned by root, mode 0600, directory 0700) into that control socket;
- connections to the abstract sockets named `/pcinstr-zygote-*` that frida-server opens, re-listened under the same names in the device's namespace, so zygote's children can report to it and spawning works.

It guarantees that frida-server's control socket is reachable only through the root-owned path, never from an app, and that frida-server dies with it (`PDEATHSIG`); when frida-server exits, the relay exits and init restarts both. Linux only.
