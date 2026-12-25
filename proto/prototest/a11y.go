package prototest

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/popcan-app/device/proto"
)

var globalActions = []string{"back", "home", "recents", "notifications", "quickSettings", "powerDialog", "lockScreen"}

func (s *Server) bridgeOn() error {
	if !s.st.Hello.Has(proto.FeatureUIBridge) {
		return unsupported()
	}
	return nil
}

func (s *Server) a11yState() proto.A11yMode {
	m := s.st.A11y
	if m.Mode == "" {
		m.Mode = proto.ReadingHidden
	}
	m.ExcludePackages = append([]string{}, m.ExcludePackages...)
	m.Bridge = m.Mode == proto.ReadingVisible
	for _, w := range s.st.Windows {
		if slices.Contains(m.ExcludePackages, w.Package) && m.Bridge {
			m.Bridge, m.Reason, m.Package = false, "excluded", w.Package
		}
	}
	if !m.Bridge && m.Reason == "" {
		m.Reason = m.Mode
	}
	m.Service = m.Bridge
	return m
}

func (s *Server) readingOff(method string, agent bool, params []byte) bool {
	s.mu.Lock()
	off := s.st.A11y.Mode == proto.ReadingOff
	s.mu.Unlock()
	if !off || method == "ui.global" {
		return false
	}
	if method == "ui.watch" || method == "ui.subscribe" {
		var p struct {
			On *bool `json:"on"`
		}
		return json.Unmarshal(params, &p) != nil || p.On == nil || *p.On
	}
	return strings.HasPrefix(method, "ui.") || agent && strings.HasPrefix(method, "web.")
}

func (s *Server) snapshot(display int) proto.UISnapshot {
	out := proto.UISnapshot{Display: display, Seq: 1, Windows: []proto.Window{}, Nodes: []proto.Node{}}
	var walk func(ns []proto.Node, parent string, w proto.Window)
	walk = func(ns []proto.Node, parent string, w proto.Window) {
		for _, n := range ns {
			f := n
			f.Ref, f.Children = "", nil
			f.NodeID = cmp.Or(n.NodeID, n.Ref)
			f.Display, f.WindowID, f.Parent = proto.Int(display), proto.Int(w.WindowID), parent
			f.ChildIDs = nil
			for _, c := range n.Children {
				f.ChildIDs = append(f.ChildIDs, cmp.Or(c.NodeID, c.Ref))
			}
			out.Nodes = append(out.Nodes, f)
			walk(n.Children, f.NodeID, w)
		}
	}
	for _, w := range s.st.Windows {
		if w.Display != display {
			continue
		}
		h := w
		h.Nodes = nil
		out.Windows = append(out.Windows, h)
		walk(w.Nodes, "", w)
	}
	return out
}

func (s *Server) byNodeID(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ref := ""
	var walk func(ns []proto.Node)
	walk = func(ns []proto.Node) {
		for _, n := range ns {
			if ref == "" && (n.NodeID == id || n.NodeID == "" && n.Ref == id) {
				ref = n.Ref
			}
			walk(n.Children)
		}
	}
	for _, w := range s.st.Windows {
		walk(w.Nodes)
	}
	return ref
}

func (s *Server) ExpireUISubscriptions() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subscribed = nil
}

func (s *Server) UISubscriptions() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.subscribed)
}

func (s *Server) a11y() {
	h := s.handlers
	h["ui.subscribe"] = func(c *Call) (any, error) {
		if err := s.bridgeOn(); err != nil {
			return nil, err
		}
		var p proto.UISubscribe
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.Display < 0 {
			return nil, &proto.Error{Code: proto.CodeBadParams}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		on := p.On == nil || *p.On
		switch {
		case on && p.Renew && slices.Contains(s.subscribed, p.Display):
		case on:
			if !slices.Contains(s.subscribed, p.Display) {
				s.subscribed = append(s.subscribed, p.Display)
			}
			snap := s.snapshot(p.Display)
			c.After(func() { s.Emit(proto.EventUISnapshot, snap) })
		default:
			s.subscribed = slices.DeleteFunc(s.subscribed, func(d int) bool { return d == p.Display })
		}
		slices.Sort(s.subscribed)
		if !on {
			return proto.UISubscribed{Displays: slices.Clone(s.subscribed)}, nil
		}
		throttle := min(max(or(p.ThrottleMs, 200), 100), 300)
		return proto.UISubscribed{Displays: slices.Clone(s.subscribed), ThrottleMs: throttle, LeaseMs: proto.UILeaseMs}, nil
	}
	h["ui.global"] = func(c *Call) (any, error) {
		if err := s.bridgeOn(); err != nil {
			return nil, err
		}
		var p proto.UIGlobal
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		i := slices.Index(globalActions, p.Action)
		if i < 0 || p.Display != nil && *p.Display < 0 {
			return nil, &proto.Error{Code: proto.CodeBadParams}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if (p.Display == nil || *p.Display == 0) && s.a11yState().Bridge || i >= 4 {
			return proto.UIGlobalDone{Via: "accessibility"}, nil
		}
		return proto.UIGlobalDone{Via: "key"}, nil
	}
	h["a11y.state"] = func(*Call) (any, error) {
		if !s.st.Hello.Has(proto.FeatureA11yMode) {
			return nil, unsupported()
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.a11yState(), nil
	}
	h["a11y.set"] = func(c *Call) (any, error) {
		if !s.st.Hello.Has(proto.FeatureA11yMode) {
			return nil, unsupported()
		}
		var p proto.A11yConfig
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.Mode != "" && !slices.Contains([]string{proto.ReadingHidden, proto.ReadingVisible, proto.ReadingOff}, p.Mode) {
			return nil, &proto.Error{Code: proto.CodeBadParams}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if p.Mode != "" {
			s.st.A11y.Mode = p.Mode
			if p.Mode == proto.ReadingOff {
				s.subscribed = nil
			}
		}
		if p.ExcludePackages != nil {
			s.st.A11y.ExcludePackages = slices.Clone(*p.ExcludePackages)
		}
		st := s.a11yState()
		c.After(func() { s.Emit(proto.EventA11yChanged, st) })
		return st, nil
	}
}
