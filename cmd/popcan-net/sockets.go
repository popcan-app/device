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
}

func (s sock) connected() bool { return !s.listen && s.remote.Port() != 0 }

// moved matches connections that would keep the path they were opened on
// although the state now puts their app on another route or on the MITM.
func moved(old, now State) func(sock) bool {
	return func(s sock) bool {
		if s.uid < firstAppUID || s.uid > lastAppUID || !s.connected() || s.remote.Addr().IsLoopback() {
			return false
		}
		was, held := old.choice(s.uid)
		is, _ := now.choice(s.uid)
		if held {
			return false
		}
		if is.Route != direct && is.Route != was.Route {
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
