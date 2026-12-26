package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strings"
	"time"

	"github.com/popcan-app/device/internal/peer"
)

const (
	downloadsPackage = "com.android.providers.downloads"
	maxAsk           = 1024
	maxHost          = 253
	maxAddresses     = 64
	maxName          = 1025
	sandboxOffset    = 10000

	// Android gives an app in the background no network. While a download runs
	// for it the app is on Android's temporary power allowlist.
	awakeFor   = 90 * time.Second
	awakeEvery = 60 * time.Second

	lookupDone = "222\x00"
)

var errAsk = errors.New("not allowed")

// fetchAsk is what the downloads provider sends for one download: with a host its
// addresses as the app would get them, without one a socket the app owns.
type fetchAsk struct {
	UID  uint32 `json:"uid"`
	Net  uint32 `json:"net,omitempty"`
	Host string `json:"host,omitempty"`
}

type answer struct {
	OK        bool     `json:"ok"`
	Error     string   `json:"error,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
	Steered   bool     `json:"steered,omitempty"`
}

// isSystemUID tells Android's own services, which stay direct in every user.
func isSystemUID(uid uint32) bool {
	return uid/perUserRange < guardedUsers && uid%perUserRange == aidSystem
}

func decodeAsk(line []byte) (fetchAsk, error) {
	var a fetchAsk
	if err := json.Unmarshal(line, &a); err != nil {
		return fetchAsk{}, fmt.Errorf("%w: not an ask", errAsk)
	}
	if !isAppOrSandboxUID(a.UID) && !isSystemUID(a.UID) {
		return fetchAsk{}, fmt.Errorf("%w: uid %d is not an app's", errAsk, a.UID)
	}
	if len(a.Host) > maxHost || a.Host == "^" || strings.ContainsFunc(a.Host, func(r rune) bool { return r <= 0x20 || r == 0x7f }) {
		return fetchAsk{}, fmt.Errorf("%w: not a host", errAsk)
	}
	return a, nil
}

// asker is the package of the app a may be asked for, empty for Android's own
// services, or an error unless the peer is the downloads provider of the same user.
func asker(peerUID uint32, a fetchAsk, list []byte) (string, error) {
	provider, ok := peer.PackageUID(list, downloadsPackage)
	if !ok || peerUID%perUserRange != provider {
		return "", fmt.Errorf("%w: peer uid %d", errAsk, peerUID)
	}
	if peerUID/perUserRange != a.UID/perUserRange {
		return "", fmt.Errorf("%w: uid %d is of another user", errAsk, a.UID)
	}
	if isSystemUID(a.UID) {
		return "", nil
	}
	id := a.UID % perUserRange
	if id > lastAppUID-sandboxOffset {
		id -= sandboxOffset
	}
	name, ok := peer.PackageOf(list, id)
	if !ok {
		return "", fmt.Errorf("%w: no app with uid %d", errAsk, a.UID)
	}
	return name, nil
}

// askResolver asks netd's resolver over rw, in the words of bionic's getaddrinfo.
// Literal addresses never get here.
func askResolver(rw io.ReadWriter, netID uint32, host string) ([]string, error) {
	const addrConfig, unspec, stream = 0x400, 0, 1
	if _, err := fmt.Fprintf(rw, "getaddrinfo %s ^ %d %d %d 0 %d\x00", host, addrConfig, unspec, stream, netID); err != nil {
		return nil, err
	}
	return readAddresses(bufio.NewReader(rw))
}

func readAddresses(r io.Reader) ([]string, error) {
	code := make([]byte, 4)
	if _, err := io.ReadFull(r, code); err != nil {
		return nil, err
	}
	if string(code) != lookupDone {
		return nil, errors.New("no address")
	}
	word := func() (n uint32, err error) {
		err = binary.Read(r, binary.BigEndian, &n)
		return n, err
	}
	block := func(limit uint32) ([]byte, error) {
		n, err := word()
		if err != nil {
			return nil, err
		}
		if n > limit {
			return nil, errors.New("an answer that is too long")
		}
		b := make([]byte, n)
		_, err = io.ReadFull(r, b)
		return b, err
	}
	var out []string
	for {
		more, err := word()
		if err != nil {
			return nil, err
		}
		if more == 0 {
			break
		}
		if len(out) == maxAddresses {
			return nil, errors.New("too many addresses")
		}
		for range 4 {
			if _, err := word(); err != nil {
				return nil, err
			}
		}
		addr, err := block(128)
		if err != nil {
			return nil, err
		}
		if _, err := block(maxName); err != nil {
			return nil, err
		}
		if a, ok := sockaddrIP(addr); ok {
			out = append(out, a.String())
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no address")
	}
	return out, nil
}

func sockaddrIP(b []byte) (netip.Addr, bool) {
	const inet, inet6 = 2, 10
	if len(b) < 2 {
		return netip.Addr{}, false
	}
	switch fam := binary.NativeEndian.Uint16(b); {
	case fam == inet && len(b) >= 8:
		return netip.AddrFrom4([4]byte(b[4:8])), true
	case fam == inet6 && len(b) >= 24:
		return netip.AddrFrom16([16]byte(b[8:24])), true
	}
	return netip.Addr{}, false
}
