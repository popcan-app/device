package prototest

import (
	"slices"

	"github.com/popcan-app/device/proto"
)

type Autofill struct {
	Offers    map[string][]proto.AutofillEntry
	Responses map[string]proto.AutofillResponse
	Typed     map[string]proto.AutofillTyped
}

func (s *Server) autofillOn() error {
	if !s.st.Hello.Has(proto.FeatureAutofill) {
		return unsupported()
	}
	return nil
}

func (s *Server) autofill() {
	locked := func(f Handler) Handler {
		return func(c *Call) (any, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if err := s.autofillOn(); err != nil {
				return nil, err
			}
			return f(c)
		}
	}
	h := s.handlers
	h["autofill.offer"] = locked(func(c *Call) (any, error) {
		var p proto.AutofillOffer
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.RequestID == "" {
			return nil, bad()
		}
		if s.st.Autofill.Offers == nil {
			s.st.Autofill.Offers = map[string][]proto.AutofillEntry{}
		}
		s.st.Autofill.Offers[p.RequestID] = slices.Clone(p.Entries)
		return proto.Empty{}, nil
	})
	h["autofill.respond"] = locked(func(c *Call) (any, error) {
		var p proto.AutofillResponse
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.RequestID == "" {
			return nil, bad()
		}
		if s.st.Autofill.Responses == nil {
			s.st.Autofill.Responses = map[string]proto.AutofillResponse{}
		}
		s.st.Autofill.Responses[p.RequestID] = p
		return proto.Answered{Answered: true}, nil
	})
	h["autofill.take"] = locked(func(c *Call) (any, error) {
		var p proto.RequestRef
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		t, ok := s.st.Autofill.Typed[p.RequestID]
		if !ok {
			return nil, &proto.Error{Code: proto.CodeNothingPending}
		}
		delete(s.st.Autofill.Typed, p.RequestID)
		return t, nil
	})
	h["autofill.fill"] = locked(func(c *Call) (any, error) {
		var p proto.AutofillFill
		if err := c.Decode(&p); err != nil {
			return nil, err
		}
		if p.EntryID == "" {
			return nil, bad()
		}
		for _, entries := range s.st.Autofill.Offers {
			if slices.ContainsFunc(entries, func(e proto.AutofillEntry) bool { return e.ID == p.EntryID }) {
				return proto.AutofillFilled{Filled: true}, nil
			}
		}
		return proto.AutofillFilled{Filled: false}, nil
	})
}
