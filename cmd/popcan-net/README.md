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

`Route` and `Mitm` are the protocol's. The desired state is validated as a whole: route ids `[a-z0-9-]{1,32}` and not `direct`, at most 16 routes, ports 1 to 65535, uids 10000 to 29999 (apps and their SDK sandboxes, user 0) and at most 8192 of them, every route a uid names must exist, and `mitm` needs the listener. A uid that is direct without MITM is dropped. An invalid state is refused (`bad_params`) and changes nothing.

## Guarantees

- An accepted `apply` is written to `/data/vendor/popcan-net/state.json` (0600, write and rename) before the kernel is touched, and loaded and applied at the next start. A state file that fails validation is ignored, so nothing is steered.
- The rules are replaced in one nf_tables transaction: the table `inet popcan_route` is deleted and rebuilt in the same batch, so there is no moment without rules. Existing connections keep their NAT binding in conntrack.
- With nothing steered there is no table, no ip rule and no route; the device behaves as without the helper.
- Every 2 s it puts back what is missing: the table, and the ip rule `fwmark 0x20000000/0x20000000 lookup 9600 pref 9600` with its `local default dev lo table 9600` route (netd deletes every ip rule but pref 0 when it starts).
- Fail-closed: a steered uid never falls back to direct. A route without a listener refuses connections; UDP a route cannot carry is rejected; IPv6 is rejected for steered uids when the kernel lacks IPv6 NAT or TPROXY; a UDP packet marked for TPROXY that would leave through anything but `lo` is dropped.
- Traffic to loopback (`oifname "lo"`) is never steered, so an app can still reach a local listener.
- At start it probes, with a throwaway table, whether the kernel takes `redirect`, `tproxy ip` and the IPv6 forms, and renders only what it takes (`available`): without TPROXY a route's UDP other than DNS is rejected and DNS goes to its `dns` port; without REDIRECT every steered connection is refused.

## Rules

`testdata/*.nft` are golden renderings (`go test ./cmd/popcan-net -update`). In short, per steered uid:

- TCP: nat output, `meta skuid vmap @tcp_policy`, then `redirect to :<route tcp>` (MITM uids: `tcp dport {ports}` to the MITM port first).
- UDP with TPROXY: route-type output chain sets `ct mark` (route index in bits 24 to 28) and the vendor fwmark bit `0x20000000`; the re-route sends it to `lo`, where prerouting matches both marks and `tproxy`s it to the route's UDP port on 127.0.0.1 or ::1.
- UDP without TPROXY: everything but port 53 is rejected and port 53 is redirected to the route's `dns` port; with no `dns` port all UDP is rejected.
- MITM uids: UDP 443 is rejected so QUIC falls back to TCP.

## Tests

`go test ./cmd/popcan-net` runs everywhere: state validation, the peer check, the line protocol against a fake kernel, golden renderings and fuzz targets. `kernel_it_test.go` (`-tags it`) applies the full golden state to a real kernel as root and checks, with clients running under app uids, that TCP, MITM, DNS fallback and TPROXY'd UDP reach the right listener with their original destination, that a direct uid and loopback are left alone, and that a deleted ip rule is restored. Run it in a throwaway container:

```sh
docker run --rm --cap-add NET_ADMIN -v "$PWD":/src -w /src golang:1.27.2-bookworm \
  sh -c 'apt-get update -qq && apt-get install -y -qq iproute2 nftables && go test -tags it -run TestKernel ./cmd/popcan-net'
```

Linux only (`main_other.go` exits).
