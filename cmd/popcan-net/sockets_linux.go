//go:build linux

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"
)

const (
	sockDestroy = 21
	tcpTimeWait = 6
	tcpListen   = 10
)

type destroyRequest []byte

func (r destroyRequest) Serialize() []byte { return r }
func (r destroyRequest) Len() int          { return len(r) }

func addrPort(ip []byte, port uint16) netip.AddrPort {
	a, _ := netip.AddrFromSlice(ip)
	return netip.AddrPortFrom(a.Unmap(), port)
}

func destroySocket(s *netlink.Socket, proto byte) error {
	b := make([]byte, 56)
	b[0], b[1] = s.Family, proto
	binary.NativeEndian.PutUint32(b[4:], 0xffffffff)
	binary.BigEndian.PutUint16(b[8:], s.ID.SourcePort)
	binary.BigEndian.PutUint16(b[10:], s.ID.DestinationPort)
	src, dst := s.ID.Source.To16(), s.ID.Destination.To16()
	if s.Family == unix.AF_INET {
		src, dst = s.ID.Source.To4(), s.ID.Destination.To4()
	}
	copy(b[12:28], src)
	copy(b[28:44], dst)
	binary.NativeEndian.PutUint32(b[44:], s.ID.Interface)
	binary.NativeEndian.PutUint32(b[48:], s.ID.Cookie[0])
	binary.NativeEndian.PutUint32(b[52:], s.ID.Cookie[1])
	req := nl.NewNetlinkRequest(sockDestroy, unix.NLM_F_ACK)
	req.AddData(destroyRequest(b))
	_, err := req.Execute(unix.NETLINK_INET_DIAG, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	return err
}

func (linuxKernel) destroy(match func(sock) bool) (int, error) {
	n := 0
	var errs []error
	own, err := net.InterfaceAddrs()
	if err != nil {
		errs = append(errs, err)
	}
	home := map[netip.Addr]bool{}
	for _, a := range own {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			home[p.Addr().Unmap()] = true
		}
	}
	for _, fam := range []uint8{unix.AF_INET, unix.AF_INET6} {
		for _, d := range []struct {
			proto byte
			dump  func(uint8) ([]*netlink.Socket, error)
		}{{tcp, netlink.SocketDiagTCP}, {udp, netlink.SocketDiagUDP}} {
			socks, err := d.dump(fam)
			if err != nil {
				errs = append(errs, fmt.Errorf("list sockets: family %d, protocol %d: %w", fam, d.proto, err))
			}
			for _, s := range socks {
				remote := addrPort(s.ID.Destination, s.ID.DestinationPort)
				if s.State == tcpTimeWait || !match(sock{uid: s.UID, proto: d.proto, listen: d.proto == tcp && s.State == tcpListen,
					local: addrPort(s.ID.Source, s.ID.SourcePort), remote: remote, home: home[remote.Addr()]}) {
					continue
				}
				if err := destroySocket(s, d.proto); err != nil {
					errs = append(errs, fmt.Errorf("close a socket of uid %d, protocol %d, state %d: %w", s.UID, d.proto, s.State, err))
					continue
				}
				n++
			}
		}
	}
	return n, errors.Join(errs...)
}
