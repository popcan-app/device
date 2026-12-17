package prototest

import (
	"slices"
	"strings"

	"github.com/popcan-app/device/proto"
)

func unsupported() error { return &proto.Error{Code: proto.CodeUnsupported} }

func (s *Server) servicesState() proto.ServicesState {
	st := s.st.Services
	st.Push = "off"
	if st.MicroG {
		st.Push = "real"
		if s.st.Device.GCM != nil {
			st.Push = s.st.Device.GCM.Mode
		}
	}
	return st
}

func (s *Server) googleAccounts() proto.GoogleAccounts {
	out := proto.GoogleAccounts{Accounts: []proto.GoogleAccount{}}
	out.Accounts = append(out.Accounts, s.st.GoogleAccounts...)
	return out
}

func (s *Server) microgOn() error {
	if !s.st.Hello.Has(proto.FeatureGoogleAccounts) {
		return unsupported()
	}
	if !s.st.Services.MicroG {
		return &proto.Error{Code: proto.CodeRejected}
	}
	return nil
}

func (s *Server) services() {
	h := s.handlers
	h["services.state"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.st.Hello.Has(proto.FeatureServices) {
			return nil, unsupported()
		}
		return s.servicesState(), nil
	}
	h["services.configure"] = func(c *Call) (any, error) {
		var p proto.ServicesConfigure
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.MicroG == nil && p.Store == nil {
			return nil, &proto.Error{Code: proto.CodeBadParams}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.st.Hello.Has(proto.FeatureServices) {
			return nil, unsupported()
		}
		before := s.servicesState()
		if p.MicroG != nil {
			s.st.Services.MicroG = *p.MicroG
		}
		if p.Store != nil {
			s.st.Services.Store = *p.Store
			if !*p.Store {
				s.storeOff(c)
			}
		}
		now := s.servicesState()
		if now.MicroG != before.MicroG || now.Store != before.Store {
			c.After(func() { s.Emit(proto.EventServicesChanged, now) })
		}
		return now, nil
	}
	h["accounts.google.list"] = func(*Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.microgOn(); err != nil {
			return nil, err
		}
		return s.googleAccounts(), nil
	}
	h["accounts.google.add"] = func(c *Call) (any, error) {
		var p proto.GoogleAccountAdd
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.microgOn(); err != nil {
			return nil, err
		}
		if s.servicesState().Push == "off" {
			return nil, &proto.Error{Code: proto.CodeRejected}
		}
		return proto.GoogleSignIn{Display: p.Display, Component: "com.google.android.gms/org.microg.gms.auth.login.LoginActivity"}, nil
	}
	h["accounts.google.remove"] = func(c *Call) (any, error) {
		var p proto.GoogleAccount
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.microgOn(); err != nil {
			return nil, err
		}
		i := slices.IndexFunc(s.st.GoogleAccounts, func(a proto.GoogleAccount) bool { return strings.EqualFold(a.Email, p.Email) })
		if i < 0 {
			return nil, notFound()
		}
		s.st.GoogleAccounts = slices.Delete(s.st.GoogleAccounts, i, i+1)
		return s.googleAccounts(), nil
	}
}
