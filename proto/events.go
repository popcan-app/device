package proto

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	DefaultEventBuffer = 256
	MaxSubscriptions   = 1024
)

type Event struct {
	Name string
	Data json.RawMessage
}

func (e Event) Decode(out any) error {
	if err := json.Unmarshal(e.Data, out); err != nil {
		return ErrProtocol
	}
	return nil
}

func DecodeEvent[T any](e Event) (T, error) {
	var v T
	err := e.Decode(&v)
	return v, err
}

type Hub struct {
	mu     sync.Mutex
	subs   map[*Subscription]struct{}
	closed bool
}

func NewHub() *Hub { return &Hub{subs: map[*Subscription]struct{}{}} }

type Subscription struct {
	C       <-chan Event
	ch      chan Event
	hub     *Hub
	names   []string
	dropped atomic.Uint64
	once    sync.Once
}

func (h *Hub) Subscribe(buffer int, names ...string) *Subscription {
	if buffer <= 0 {
		buffer = DefaultEventBuffer
	}
	ch := make(chan Event, buffer)
	s := &Subscription{C: ch, ch: ch, hub: h, names: names}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || len(h.subs) >= MaxSubscriptions {
		s.once.Do(func() { close(ch) })
		return s
	}
	h.subs[s] = struct{}{}
	return s
}

func (s *Subscription) Dropped() uint64 { return s.dropped.Load() }

func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	if _, ok := s.hub.subs[s]; ok {
		delete(s.hub.subs, s)
		s.once.Do(func() { close(s.ch) })
	}
}

func (s *Subscription) wants(name string) bool {
	if len(s.names) == 0 {
		return true
	}
	for _, n := range s.names {
		if n == name || strings.HasSuffix(n, ".*") && strings.HasPrefix(name, n[:len(n)-1]) {
			return true
		}
	}
	return false
}

func (h *Hub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		if !s.wants(e.Name) {
			continue
		}
		select {
		case s.ch <- e:
		default:
			s.dropped.Add(1)
		}
	}
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for s := range h.subs {
		s.once.Do(func() { close(s.ch) })
	}
	h.subs = nil
}
