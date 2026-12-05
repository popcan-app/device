# popcan-net

Installed as `/vendor/bin/popcan-net` (root, 0700) and started by init at `post-fs-data`, before zygote starts any app. It steers each app's traffic by its uid into per-route listener ports on loopback, inside Android's own network namespace. Only the Popcan system app drives it; the device protocol's `net.*` methods ([docs/PROTOCOL.md](../../docs/PROTOCOL.md#network-routes)) are the public face.

## Socket

Abstract `@popcan.net`, one JSON object per line, the same framing as `@popcan.device`. A connection is accepted only from uid 0 or the uid `/data/system/packages.list` gives `app.popcan.device`, read again for each connection; anything else is closed before a byte is read (SO_PEERCRED). Without SELinux every app can reach an abstract socket, so this check is the only protection.

| Method | Params | Result |
|---|---|---|
| `ping` | | `{}` |
| `state` | | `{available:{redirect, tproxy, ipv6}, applied, error?, routes:[id], uids}` |
| `apply` | `{routes:[Route], mitm?:Mitm, uids:{"<uid>":{route, mitm?}}}` | as `state`, after the rules were replaced |
| `rules` | | `{text}`: the rules as rendered now, in nft's syntax |
| `flushDns` | `{netIds:[n]}` | runs `service call dnsresolver 11 i32 <n>` for each |
| `guard` | | `{applied, error?, ports, extraPorts, extraSubnets, interfaces, subnets, dns}`: the app isolation table as applied now |
| `guard.set` | `{ports:[port], subnets?:[cidr]}` | as `guard`: replaces the extra ports (at most 64, 1 to 65535) and extra subnets (at most 32, no wider than /8 for IPv4 or /16 for IPv6, not loopback), written to `/data/vendor/popcan-net/guard.json` before the table is rebuilt |
| `guard.rules` | | `{text}`: the isolation table in nft's syntax |

`Route` and `Mitm` are the protocol's. The desired state is validated as a whole: route ids `[a-z0-9-]{1,32}` and not `direct`, at most 16 routes, ports 1 to 65535, uids 10000 to 29999 (apps and their SDK sandboxes, user 0) and at most 8192 of them, every route a uid names must exist, and `mitm` needs the listener. A uid that is direct without MITM is dropped. An invalid state is refused (`bad_params`) and changes nothing.

## Guarantees

- An accepted `apply` is written to `/data/vendor/popcan-net/state.json` (0600, write and rename) before the kernel is touched, and loaded and applied at the next start. A state file that fails validation is ignored, so nothing is steered.
- The rules are replaced in one nf_tables transaction: the table `inet popcan_route` is deleted and rebuilt in the same batch, so there is no moment without rules. Existing connections keep their NAT binding in conntrack.
- With nothing steered there is no table, no ip rule and no route; the device behaves as without the helper.
- Every 2 s it puts back what is missing: the table, and the ip rule `fwmark 0x20000000/0x20000000 lookup 9600 pref 9600` with its `local default dev lo table 9600` route (netd deletes every ip rule but pref 0 when it starts).
- Fail-closed: a steered uid never falls back to direct. A route without a listener refuses connections; UDP a route cannot carry is rejected; IPv6 is rejected for steered uids when the kernel lacks IPv6 NAT or TPROXY; a UDP packet marked for TPROXY that would leave through anything but `lo` is dropped.
- Traffic to loopback (`oifname "lo"`) is never steered, so an app can still reach a local listener.
- At start it probes, with a throwaway table, whether the kernel takes `redirect`, `tproxy ip` and the IPv6 forms, and renders only what it takes (`available`): without TPROXY a route's UDP other than DNS is rejected and DNS goes to its `dns` port; without REDIRECT every steered connection is refused.

## App isolation

App uids must not reach root adbd, the sidecars' listeners or the container's network. The table `inet popcan_guard` does that on the output hook at priority -250, before netd's chains and before any `oifname "lo" accept`: a socket whose uid is an app uid (`uid % 100000` in 10000 to 29999 or 90000 to 99999 for users 0 to 99, which covers apps, SDK sandboxes and isolated processes of every user and work profile, and every uid from 10000000 up) jumps to a chain that rejects (TCP reset, ICMP port unreachable otherwise):

- any port in the guard's list on any of the device's own addresses (`fib daddr type local`: 127.0.0.0/8, ::1 and the interfaces' addresses): 5555 (adbd) always, every route's `tcp`, `udp` and `dns` port and the MITM port from the applied state, and the extra ports set with `guard.set`. A listener port stays in the list for the rest of the boot after its route or the MITM goes away (the 64 most recent), and a new one is added before the steering that uses it;
- anything leaving through an interface the container runtime created (`eth0`, `eth1`, … under Docker), and anything addressed to those interfaces' subnets (their link-local prefixes excluded), to `169.254.0.0/16` (cloud metadata services) and to the extra subnets set with `guard.set` (the Docker host's other addresses, the host's LAN), except TCP and UDP port 53 to a resolver from the runtime's `/etc/resolv.conf` that lies in one of them.

Ports not in the list stay open on loopback, so apps keep talking to their own local servers, and apps' normal traffic leaves through Wi-Fi or the Ethernet `uplink0`, which the image creates after the snapshot.

- `popcan-net -guard`, run by popcan-init before Android starts, records the runtime's interfaces, subnets and resolvers in `/dev/.popcan-guard.json` and applies the table with the persisted state's ports, so the guard exists before any app; if the kernel refuses it the container stops.
- The daemon reads that record (or takes a fresh snapshot without one) and every 2 s adds what the runtime connected since: an interface named `eth<N>` that wasn't there at boot, or a new address on a recorded one. Nothing is dropped from the record while the device runs. It rebuilds the table in one transaction whenever the applied state or the extra ports change, and puts it back within 2 s if it disappears.
- Every 2 s it also keeps two ip rule sets on the main table for the recorded interfaces: `from <address> lookup main pref 9502` for each of their addresses and `to <subnet> lookup main pref 9503` for each subnet (IPv4 and IPv6, link-local excluded). Root and the sidecar then answer on every container network from its own interface and reach those networks without binding a source address, while Android's networks keep netd's routing. netd deletes them when it starts; they're back within 2 s.
- The table never depends on the system app: with no routes and no extra ports adbd's port and the container's network are still closed to apps.

## Rules

`testdata/*.nft` are golden renderings (`go test ./cmd/popcan-net -update`). In short, per steered uid:

- TCP: nat output, `meta skuid vmap @tcp_policy`, then `redirect to :<route tcp>` (MITM uids: `tcp dport {ports}` to the MITM port first).
- UDP with TPROXY: route-type output chain sets `ct mark` (route index in bits 24 to 28) and the vendor fwmark bit `0x20000000`; the re-route sends it to `lo`, where prerouting matches both marks and `tproxy`s it to the route's UDP port on 127.0.0.1 or ::1.
- UDP without TPROXY: everything but port 53 is rejected and port 53 is redirected to the route's `dns` port; with no `dns` port all UDP is rejected.
- MITM uids: UDP 443 is rejected so QUIC falls back to TCP.

## Tests

`guard_it_test.go` (`-tags it`, `-run TestGuardKernel`) applies the isolation table to a real kernel with a dummy `eth9` and checks that clients under app uids of users 0 and 10, an SDK sandbox uid, an isolated-process uid and uids above 10000000 are refused on port 5555 at 127.0.0.1, 127.0.0.2 and the interface address, on a protected loopback port, on the subnet and through the interface, while an unprotected loopback port stays open and uids 0, 1000, 2000, 65532 and 101000 reach everything.


`go test ./cmd/popcan-net` runs everywhere: state validation, the peer check, the line protocol against a fake kernel, golden renderings and fuzz targets. `kernel_it_test.go` (`-tags it`) applies the full golden state to a real kernel as root and checks, with clients running under app uids, that TCP, MITM, DNS fallback and TPROXY'd UDP reach the right listener with their original destination, that a direct uid and loopback are left alone, and that a deleted ip rule is restored. Run it in a throwaway container:

```sh
docker run --rm --cap-add NET_ADMIN -v "$PWD":/src -w /src golang:1.27.2-bookworm \
  sh -c 'apt-get update -qq && apt-get install -y -qq iproute2 nftables && go test -mod=mod -tags it -run "TestKernel|TestGuardKernel" ./cmd/popcan-net'
```

Linux only (`main_other.go` exits).
