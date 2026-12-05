package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/popcan-app/device/proto"
)

var peerUID = -1

func dialer(addr string) proto.Dialer {
	var d proto.Dialer = proto.DialerFunc(func(ctx context.Context, _ string) (net.Conn, error) {
		d := net.Dialer{Timeout: 5 * time.Second}
		if strings.HasPrefix(addr, "@") {
			return d.DialContext(ctx, "unix", addr)
		}
		return d.DialContext(ctx, "tcp", addr)
	})
	if peerUID >= 0 && strings.HasPrefix(addr, "@") {
		d = proto.PeerDialer{Dialer: d, UID: uint32(peerUID)}
	}
	return d
}

type pending struct {
	id     int64
	method string
	params any
}

type session struct {
	conn    *proto.Conn
	events  *proto.Subscription
	calls   chan pending
	replies chan message
	timeout time.Duration
	nextID  int64
	waiting int
}

func connect(addr string, timeout time.Duration) (*session, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	nc, err := dialer(addr).Dial(ctx, proto.SocketDevice)
	if err != nil {
		return nil, err
	}
	hub := proto.NewHub()
	events := hub.Subscribe(proto.DefaultEventBuffer)
	c, err := proto.NewConn(ctx, nc, proto.ConnOptions{Hub: hub, MaxLine: 1 << 24})
	if err != nil {
		_ = nc.Close()
		return nil, err
	}
	s := &session{conn: c, events: events, calls: make(chan pending, 64), replies: make(chan message, 64), timeout: timeout}
	go s.run()
	return s, nil
}

func (s *session) run() {
	for p := range s.calls {
		raw, err := s.conn.Raw(context.Background(), p.method, p.params)
		id, ok := p.id, err == nil
		m := message{ID: &id, OK: &ok, Result: raw}
		if err != nil {
			m.Error = &wireError{Code: "failed", Message: err.Error()}
			if e, isDevice := errors.AsType[*proto.Error](err); isDevice {
				m.Error = &wireError{Code: e.Code, Message: e.Message}
			}
		}
		s.replies <- m
	}
}

func (s *session) Close() error {
	close(s.calls)
	return s.conn.Close()
}

func (s *session) send(method string, params any) error {
	if params == nil {
		params = struct{}{}
	}
	s.nextID++
	select {
	case s.calls <- pending{s.nextID, method, params}:
		s.waiting++
		return nil
	case <-s.conn.Done():
		return closed(s.conn.Err())
	}
}

func (s *session) next() (message, error) {
	var expire <-chan time.Time
	if s.timeout > 0 {
		t := time.NewTimer(s.timeout)
		defer t.Stop()
		expire = t.C
	}
	if s.waiting > 0 {
		select {
		case m := <-s.replies:
			s.waiting--
			return m, nil
		case <-expire:
			return message{}, errors.New("timed out")
		}
	}
	select {
	case e, ok := <-s.events.C:
		return s.event(e, ok)
	case <-s.conn.Done():
		select {
		case e, ok := <-s.events.C:
			return s.event(e, ok)
		default:
		}
		return message{}, closed(s.conn.Err())
	case <-expire:
		return message{}, errors.New("timed out")
	}
}

func (s *session) event(e proto.Event, ok bool) (message, error) {
	if !ok {
		return message{}, closed(s.conn.Err())
	}
	return message{Event: e.Name, Data: e.Data}, nil
}

func closed(err error) error {
	if err == nil || errors.Is(err, proto.ErrClosed) {
		return errors.New("connection closed")
	}
	return err
}

func (m message) line() string {
	if m.Event != "" {
		b, _ := json.Marshal(map[string]any{"event": m.Event, "data": m.Data})
		return string(b)
	}
	b, _ := json.Marshal(m)
	return string(b)
}
