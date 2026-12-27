package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	maxRoutes    = 16
	maxUIDs      = 8192
	maxMitmPorts = 16
	maxProxyLen  = 256
	maxStateSize = 1 << 20
	firstAppUID  = 10000
	lastAppUID   = 29999
	direct       = "direct"
	aidDNS       = 1051

	// Android services that send for apps: the system server opens the UDP
	// socket an app encapsulates IPsec in, the media server plays rtsp://.
	aidSystem = 1000
	aidMedia  = 1013
)

func isAppOrSandboxUID(uid uint32) bool {
	user := uid / perUserRange
	appID := uid % perUserRange
	return user < guardedUsers && appID >= firstAppUID && appID <= lastAppUID
}

type Route struct {
	ID    string `json:"id"`
	TCP   int    `json:"tcp"`
	UDP   int    `json:"udp,omitempty"`
	DNS   int    `json:"dns,omitempty"`
	Proxy string `json:"proxy,omitempty"`

	number int
}

// numbered gives each route the number that marks its packets on their way to
// the listener. A route keeps its number, and a new one gets none that a
// packet under way may still bear.
func numbered(s State, before ...State) State {
	s.Routes = slices.Clone(s.Routes)
	numbers := map[string]int{}
	seen := map[int]bool{}
	for _, b := range before {
		for _, r := range b.Routes {
			if _, ok := numbers[r.ID]; !ok {
				numbers[r.ID] = r.number
			}
			seen[r.number] = true
		}
	}
	taken := map[int]bool{}
	for i, r := range s.Routes {
		if n := numbers[r.ID]; n > 0 && !taken[n] {
			s.Routes[i].number, taken[n] = n, true
		}
	}
	for i := range s.Routes {
		for _, free := range []func(int) bool{func(n int) bool { return !taken[n] && !seen[n] }, func(n int) bool { return !taken[n] }} {
			for n := 1; n <= ctMarkMask/ctMarkStep && s.Routes[i].number == 0; n++ {
				if free(n) {
					s.Routes[i].number, taken[n] = n, true
				}
			}
		}
	}
	return s
}

type Mitm struct {
	TCP   int    `json:"tcp"`
	Ports []int  `json:"ports,omitempty"`
	QUIC  string `json:"quic,omitempty"`
}

type DNS struct {
	Port     int  `json:"port"`
	Resolver bool `json:"resolver,omitempty"`
}

type Choice struct {
	Route string `json:"route"`
	Mitm  bool   `json:"mitm,omitempty"`
	DNS   bool   `json:"dns,omitempty"`
}

// Default is what app uids missing from State.UIDs get: a choice, or with
// Reject nothing at all until they are listed.
type Default struct {
	Choice
	Reject bool `json:"reject,omitempty"`
}

type State struct {
	Routes  []Route           `json:"routes"`
	Mitm    *Mitm             `json:"mitm,omitempty"`
	DNS     *DNS              `json:"dns,omitempty"`
	Default *Default          `json:"default,omitempty"`
	UIDs    map[uint32]Choice `json:"uids"`
	Senders []uint32          `json:"senders,omitempty"`

	ending []uint32
}

func (s State) steers(uid uint32) bool {
	c, rejected := s.choice(uid)
	return rejected || c.Mitm || c.Route != direct
}

var errState = errors.New("invalid state")

func badState(format string, a ...any) error {
	return fmt.Errorf("%w: %s", errState, fmt.Sprintf(format, a...))
}

func decodeState(b []byte) (State, error) {
	if len(b) > maxStateSize {
		return State{}, badState("larger than %d bytes", maxStateSize)
	}
	var raw struct {
		Routes  []Route           `json:"routes"`
		Mitm    *Mitm             `json:"mitm"`
		DNS     *DNS              `json:"dns"`
		Default *Default          `json:"default"`
		UIDs    map[string]Choice `json:"uids"`
		Senders []uint32          `json:"senders"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&raw); err != nil {
		return State{}, badState("not a state object")
	}
	if len(raw.UIDs) > maxUIDs {
		return State{}, badState("more than %d uids", maxUIDs)
	}
	if len(raw.Senders) > maxUIDs {
		return State{}, badState("more than %d senders", maxUIDs)
	}
	s := State{Routes: raw.Routes, Mitm: raw.Mitm, DNS: raw.DNS, Default: raw.Default, Senders: raw.Senders, UIDs: make(map[uint32]Choice, len(raw.UIDs))}
	for k, c := range raw.UIDs {
		u, err := strconv.ParseUint(k, 10, 32)
		if err != nil || strconv.FormatUint(u, 10) != k {
			return State{}, badState("uid %q is not a number", k)
		}
		s.UIDs[uint32(u)] = c
	}
	if err := s.normalize(); err != nil {
		return State{}, err
	}
	return s, nil
}

func validID(id string) bool {
	if id == "" || len(id) > 32 || id == direct {
		return false
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

func validPort(p int, optional bool) bool {
	return (optional && p == 0) || (p >= 1 && p <= 65535)
}

func (s *State) normalize() error {
	if len(s.Routes) > maxRoutes {
		return badState("more than %d routes", maxRoutes)
	}
	seen := map[string]bool{}
	for _, r := range s.Routes {
		if !validID(r.ID) {
			return badState("route id must match [a-z0-9-]{1,32} and not be %q", direct)
		}
		if seen[r.ID] {
			return badState("route %s is listed twice", r.ID)
		}
		seen[r.ID] = true
		if !validPort(r.TCP, false) || !validPort(r.UDP, true) || !validPort(r.DNS, true) {
			return badState("route %s: ports must be 1 to 65535", r.ID)
		}
		if len(r.Proxy) > maxProxyLen || strings.ContainsFunc(r.Proxy, func(c rune) bool { return c < 0x20 || c == 0x7f }) {
			return badState("route %s: proxy is too long or holds control characters", r.ID)
		}
	}
	if m := s.Mitm; m != nil {
		if !validPort(m.TCP, false) {
			return badState("mitm: tcp must be 1 to 65535")
		}
		if m.Ports == nil {
			m.Ports = []int{80, 443}
		}
		if len(m.Ports) == 0 || len(m.Ports) > maxMitmPorts {
			return badState("mitm: 1 to %d ports", maxMitmPorts)
		}
		for _, p := range m.Ports {
			if !validPort(p, false) {
				return badState("mitm: ports must be 1 to 65535")
			}
		}
		m.Ports = slices.Clone(m.Ports)
		slices.Sort(m.Ports)
		m.Ports = slices.Compact(m.Ports)
		if m.QUIC == "" {
			m.QUIC = "reject"
		}
		if m.QUIC != "reject" {
			return badState("mitm: quic must be reject")
		}
	}
	if s.DNS != nil && !validPort(s.DNS.Port, false) {
		return badState("dns: port must be 1 to 65535")
	}
	check := func(who string, c Choice) (Choice, error) {
		if c.Route == "" {
			c.Route = direct
		}
		if c.Route != direct && !seen[c.Route] {
			return c, badState("%s: no route %s", who, c.Route)
		}
		if c.Mitm && s.Mitm == nil {
			return c, badState("%s: mitm without a mitm listener", who)
		}
		if c.DNS && s.DNS == nil {
			return c, badState("%s: dns without a dns listener", who)
		}
		if c.DNS && c.Route != direct {
			return c, badState("%s: dns on route %s, which carries its own dns", who, c.Route)
		}
		return c, nil
	}
	if s.Default != nil {
		c, err := check("default", s.Default.Choice)
		if err != nil {
			return err
		}
		switch {
		case s.Default.Reject:
			s.Default = &Default{Choice: Choice{Route: direct}, Reject: true}
		case c == Choice{Route: direct}:
			s.Default = nil
		default:
			s.Default = &Default{Choice: c}
		}
	}
	for u, c := range s.UIDs {
		if !isAppOrSandboxUID(u) {
			return badState("uid %d is not an app uid", u)
		}
		c, err := check(fmt.Sprintf("uid %d", u), c)
		if err != nil {
			return err
		}
		if s.Default == nil && c == (Choice{Route: direct}) {
			delete(s.UIDs, u)
			continue
		}
		s.UIDs[u] = c
	}
	for _, u := range s.Senders {
		if !isAppOrSandboxUID(u) {
			return badState("sender %d is not an app uid", u)
		}
	}
	slices.Sort(s.Senders)
	s.Senders = slices.Compact(s.Senders)
	return nil
}

func (s State) routed() bool {
	if len(s.ending) > 0 {
		return true
	}
	if s.Default != nil && s.Default.Route != direct {
		return true
	}
	for _, c := range s.UIDs {
		if c.Route != direct {
			return true
		}
	}
	return false
}

// held are the senders while some app has a route, whatever their own choice:
// nobody can tell which app they send for.
func (s State) held() []uint32 {
	if !s.routed() && (s.Default == nil || !s.Default.Reject) {
		return nil
	}
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(s.Senders, s.ending))))
}

// leaving is now with every app whose route has ended since old refused
// everything, for as long as it takes to close what is open on that route.
func leaving(old, now State) (State, bool) {
	uids := maps.Clone(now.UIDs)
	if uids == nil {
		uids = map[uint32]Choice{}
	}
	steps := now
	for uid := range old.UIDs {
		if _, ok := uids[uid]; !ok {
			uids[uid], _ = now.choice(uid)
		}
	}
	for uid := range uids {
		was, _ := old.choice(uid)
		if is, _ := now.choice(uid); was.Route != direct && is.Route == direct {
			steps.ending = append(steps.ending, uid)
		}
	}
	unlisted := old.Default != nil && old.Default.Route != direct && (now.Default == nil || now.Default.Route == direct)
	if !unlisted && len(steps.ending) == 0 {
		return now, false
	}
	slices.Sort(steps.ending)
	if unlisted && (now.Default == nil || !now.Default.Reject) {
		steps.UIDs, steps.Default = uids, &Default{Choice: Choice{Route: direct}, Reject: true}
	}
	return steps, true
}

func (s State) choice(uid uint32) (c Choice, rejected bool) {
	if c, ok := s.UIDs[uid]; ok {
		return c, false
	}
	if s.Default != nil && isAppOrSandboxUID(uid) {
		return s.Default.Choice, s.Default.Reject
	}
	return Choice{Route: direct}, false
}

func (s State) route(id string) (Route, bool) {
	for _, r := range s.Routes {
		if r.ID == id {
			return r, true
		}
	}
	return Route{}, false
}

func (s State) sortedUIDs() []uint32 {
	out := make([]uint32, 0, len(s.UIDs))
	for u := range s.UIDs {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (s State) encode() ([]byte, error) {
	if s.UIDs == nil {
		s.UIDs = map[uint32]Choice{}
	}
	if s.Routes == nil {
		s.Routes = []Route{}
	}
	return json.MarshalIndent(s, "", "  ")
}
