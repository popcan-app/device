package proto

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	DefaultHelloTimeout = 15 * time.Second
	DefaultMaxPending   = 1024
)

type ConnOptions struct {
	MaxLine      int
	HelloTimeout time.Duration
	MaxPending   int
	Hub          *Hub
}

type reply struct {
	result json.RawMessage
	err    error
}

type Conn struct {
	API
	rwc     io.ReadWriteCloser
	opt     ConnOptions
	hub     *Hub
	ownHub  bool
	hello   Hello
	nextID  atomic.Uint64
	wmu     sync.Mutex
	mu      sync.Mutex
	pending map[uint64]chan reply
	done    chan struct{}
	err     error
	once    sync.Once
}

type deadliner interface {
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
}

func NewConn(ctx context.Context, rwc io.ReadWriteCloser, opt ConnOptions) (*Conn, error) {
	if opt.MaxLine <= 0 {
		opt.MaxLine = DefaultMaxLine
	}
	if opt.HelloTimeout <= 0 {
		opt.HelloTimeout = DefaultHelloTimeout
	}
	if opt.MaxPending <= 0 {
		opt.MaxPending = DefaultMaxPending
	}
	c := &Conn{rwc: rwc, opt: opt, hub: opt.Hub, pending: map[uint64]chan reply{}, done: make(chan struct{})}
	if c.hub == nil {
		c.hub, c.ownHub = NewHub(), true
	}
	c.API = API{c}
	hello := make(chan error, 1)
	go c.read(hello)
	timer := time.NewTimer(opt.HelloTimeout)
	defer timer.Stop()
	select {
	case err := <-hello:
		if err != nil {
			c.fail(err)
			return nil, err
		}
		return c, nil
	case <-timer.C:
		c.fail(ErrProtocol)
		return nil, ErrProtocol
	case <-ctx.Done():
		c.fail(ErrClosed)
		return nil, ctx.Err()
	}
}

func (c *Conn) Hello() Hello { return c.hello }

func (c *Conn) Subscribe(buffer int, names ...string) *Subscription {
	return c.hub.Subscribe(buffer, names...)
}

func (c *Conn) Done() <-chan struct{} { return c.done }

func (c *Conn) Err() error {
	select {
	case <-c.done:
		return c.err
	default:
		return nil
	}
}

func (c *Conn) Close() error {
	c.fail(ErrClosed)
	return nil
}

func (c *Conn) inFlight() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pending)
}

func (c *Conn) fail(err error) {
	c.once.Do(func() {
		c.mu.Lock()
		c.err = err
		pending := c.pending
		c.pending = nil
		c.mu.Unlock()
		_ = c.rwc.Close()
		for _, ch := range pending {
			ch <- reply{err: err}
		}
		if c.ownHub {
			c.hub.Close()
		}
		close(c.done)
	})
}

func (c *Conn) read(hello chan<- error) {
	defer func() {
		if r := recover(); r != nil {
			c.fail(ErrProtocol)
			select {
			case hello <- ErrProtocol:
			default:
			}
		}
	}()
	r := bufio.NewReaderSize(c.rwc, 64<<10)
	first := true
	for {
		line, err := readLine(r, c.opt.MaxLine)
		if err != nil {
			err = classify(err)
			if first {
				hello <- err
			}
			c.fail(err)
			return
		}
		m, err := Decode(line)
		if first {
			first = false
			if err == nil && m.Event != "hello" {
				err = ErrProtocol
			}
			if err == nil {
				c.hello, err = DecodeHello(m.Data)
			}
			hello <- err
			if err != nil {
				c.fail(err)
				return
			}
			c.hub.Publish(Event{Name: m.Event, Data: m.Data})
			continue
		}
		if err != nil {
			c.fail(err)
			return
		}
		if !m.Reply {
			c.hub.Publish(Event{Name: m.Event, Data: m.Data})
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[m.ID]
		delete(c.pending, m.ID)
		c.mu.Unlock()
		if !ok {
			continue
		}
		if m.OK {
			ch <- reply{result: m.Result}
		} else {
			ch <- reply{err: m.Err}
		}
	}
}

func classify(err error) error {
	switch {
	case errors.Is(err, ErrTooLarge):
		return ErrTooLarge
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed), errors.Is(err, io.ErrClosedPipe):
		return ErrClosed
	}
	return ErrClosed
}

func (c *Conn) Call(ctx context.Context, method string, params, out any) error {
	err := c.send(ctx, method, params, out)
	if ns, ok := errors.AsType[notSent](err); ok {
		return ns.err
	}
	return err
}

func (c *Conn) send(ctx context.Context, method string, params, out any) error {
	id := c.nextID.Add(1)
	line, err := encodeRequest(ctx, id, method, params)
	if err != nil {
		return err
	}
	ch := make(chan reply, 1)
	c.mu.Lock()
	if c.pending == nil {
		c.mu.Unlock()
		return notSent{c.closedErr()}
	}
	if len(c.pending) >= c.opt.MaxPending {
		c.mu.Unlock()
		return &Error{Code: CodeBusy, Message: "too many calls in flight"}
	}
	c.pending[id] = ch
	c.mu.Unlock()
	if err := c.write(ctx, line); err != nil {
		c.forget(id)
		if errors.Is(err, ErrClosed) {
			return notSent{err}
		}
		return err
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return r.err
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(r.result, out); err != nil {
			return ErrProtocol
		}
		return nil
	case <-ctx.Done():
		c.forget(id)
		return ctx.Err()
	}
}

type notSent struct{ err error }

func (e notSent) Error() string { return e.err.Error() }

func (e notSent) Unwrap() error { return e.err }

func (c *Conn) closedErr() error {
	<-c.done
	if c.err != nil {
		return c.err
	}
	return ErrClosed
}

func (c *Conn) forget(id uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, id)
}

func (c *Conn) write(ctx context.Context, line []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if d, ok := c.rwc.(deadliner); ok {
		if dl, ok := ctx.Deadline(); ok {
			_ = d.SetWriteDeadline(dl)
		} else {
			_ = d.SetWriteDeadline(time.Time{})
		}
	}
	if _, err := c.rwc.Write(line); err != nil {
		c.fail(ErrClosed)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrClosed
	}
	return nil
}
