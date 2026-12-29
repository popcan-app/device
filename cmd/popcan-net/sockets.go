package main

import (
	"net/netip"
	"slices"
)

type sock struct {
	uid    uint32
	proto  byte
	local  netip.AddrPort
	remote netip.AddrPort
	listen bool
	home   bool
}

func (s sock) connected() bool { return !s.listen && s.remote.Port() != 0 }

func (s sock) receives() bool { return s.listen || s.proto == udp && s.remote.Port() == 0 }

// moved matches connections that would keep the path they were opened on
// although the state now takes their app off that route, puts it on another or
// on the MITM. What goes to the phone itself has no path to keep.
func moved(old, now State) func(sock) bool {
	before, after := old.held(), now.held()
	return func(s sock) bool {
		if !isAppOrSandboxUID(s.uid) || !s.connected() || s.home || s.remote.Addr().IsLoopback() {
			return false
		}
		if slices.Contains(after, s.uid) {
			return !slices.Contains(before, s.uid)
		}
		was, held := old.choice(s.uid)
		is, nowHeld := now.choice(s.uid)
		if held {
			return false
		}
		if nowHeld || is.Route != was.Route {
			return true
		}
		if !is.Mitm || was.Mitm {
			return false
		}
		if s.proto == udp {
			return s.remote.Port() == 443
		}
		return slices.Contains(now.Mitm.Ports, int(s.remote.Port()))
	}
}

func squatting(ports []int) func(sock) bool {
	return func(s sock) bool {
		return isAppUID(s.uid) && s.receives() && slices.Contains(ports, int(s.local.Port()))
	}
}
