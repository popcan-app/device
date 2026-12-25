package proto

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	DefaultConns       = 2
	MaxConns           = 16
	DefaultCallTimeout = 30 * time.Second
)

type Options struct {
	Conns       int
	Conn        ConnOptions
	CallTimeout time.Duration
	Backoff     func(attempt int) time.Duration
}

func DefaultBackoff(attempt int) time.Duration {
	d := 100 * time.Millisecond
	for range min(attempt, 6) {
		d *= 2
	}
	return min(d, 5*time.Second)
}

type Client struct {
	API
	d       Dialer
	opt     Options
	hub     *Hub
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	mu      sync.Mutex
	slots   []*Conn
	changed chan struct{}
	hello   Hello
	err     error
	ready   chan struct{}
	once    sync.Once
}

func Dial(ctx context.Context, d Dialer, opt Options) (*Client, error) {
	if opt.Conns <= 0 {
		opt.Conns = DefaultConns
	}
	opt.Conns = min(opt.Conns, MaxConns)
	if opt.CallTimeout <= 0 {
		opt.CallTimeout = DefaultCallTimeout
	}
	if opt.Backoff == nil {
		opt.Backoff = DefaultBackoff
	}
	c := &Client{d: d, opt: opt, hub: NewHub(), slots: make([]*Conn, opt.Conns), changed: make(chan struct{}), ready: make(chan struct{})}
	c.API = API{c}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	for i := range opt.Conns {
		c.wg.Add(1)
		go c.run(i)
	}
	select {
	case <-c.ready:
		c.mu.Lock()
		err := c.err
		c.mu.Unlock()
		if err != nil {
			c.Close()
			return nil, err
		}
		return c, nil
	case <-ctx.Done():
		c.Close()
		return nil, ctx.Err()
	}
}

func (c *Client) Dialer() Dialer { return c.d }

func (c *Client) Hello() Hello {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hello
}

func (c *Client) WaitReady(ctx context.Context) error {
	sub := c.Subscribe(1, EventDeviceReady)
	defer sub.Close()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		h := c.Hello()
		if !h.Has(FeatureReady) || h.Ready {
			return nil
		}
		if st, err := c.DeviceState(ctx); err == nil && st.Ready {
			return nil
		}
		select {
		case _, ok := <-sub.C:
			if !ok {
				return ErrClosed
			}
			return nil
		case <-tick.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (c *Client) Subscribe(buffer int, names ...string) *Subscription {
	return c.hub.Subscribe(buffer, names...)
}

func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *Client) Connected() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, s := range c.slots {
		if s != nil {
			n++
		}
	}
	return n
}

func (c *Client) Close() error {
	c.cancel()
	c.mu.Lock()
	slots := append([]*Conn(nil), c.slots...)
	c.mu.Unlock()
	for _, s := range slots {
		if s != nil {
			_ = s.Close()
		}
	}
	c.wg.Wait()
	c.hub.Close()
	return nil
}

func (c *Client) set(i int, conn *Conn, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.slots[i] = conn
	if conn != nil {
		c.hello = conn.Hello()
	}
	if err != nil && c.err == nil {
		c.err = err
	}
	close(c.changed)
	c.changed = make(chan struct{})
	if i == 0 && conn != nil || err != nil {
		c.once.Do(func() { close(c.ready) })
	}
}

func (c *Client) run(i int) {
	defer c.wg.Done()
	attempt := 0
	for c.ctx.Err() == nil {
		conn, err := c.connect(i)
		if err == nil {
			attempt = 0
			c.set(i, conn, nil)
			select {
			case <-conn.Done():
			case <-c.ctx.Done():
				_ = conn.Close()
			}
			c.set(i, nil, nil)
		} else if errors.Is(err, ErrVersion) {
			c.set(i, nil, err)
			return
		}
		t := time.NewTimer(c.opt.Backoff(attempt))
		attempt++
		select {
		case <-t.C:
		case <-c.ctx.Done():
			t.Stop()
			return
		}
	}
}

func (c *Client) connect(i int) (*Conn, error) {
	ctx, cancel := context.WithTimeout(c.ctx, DefaultHelloTimeout)
	defer cancel()
	nc, err := c.d.Dial(ctx, SocketDevice)
	if err != nil {
		return nil, ErrClosed
	}
	opt := c.opt.Conn
	opt.Hub = nil
	if i == 0 {
		opt.Hub = c.hub
	}
	return NewConn(ctx, nc, opt)
}

func (c *Client) pick(ctx context.Context, lane int) (*Conn, error) {
	for {
		c.mu.Lock()
		if c.err != nil {
			err := c.err
			c.mu.Unlock()
			return nil, err
		}
		var best *Conn
		if lane >= 0 {
			best = c.slots[lane%len(c.slots)]
		} else {
			load := 0
			for _, s := range c.slots {
				if s == nil {
					continue
				}
				if n := s.inFlight(); best == nil || n < load {
					best, load = s, n
				}
			}
		}
		changed := c.changed
		c.mu.Unlock()
		if best != nil && best.Err() == nil {
			return best, nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-c.ctx.Done():
			return nil, ErrClosed
		}
	}
}

func (c *Client) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.opt.CallTimeout)
}

func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	return c.call(ctx, -1, method, params, out)
}

func (c *Client) call(ctx context.Context, lane int, method string, params, out any) error {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()
	for {
		conn, err := c.pick(ctx, lane)
		if err != nil {
			return err
		}
		err = conn.send(ctx, method, params, out)
		if ns, ok := errors.AsType[notSent](err); ok {
			if ctx.Err() != nil || c.ctx.Err() != nil {
				return ns.err
			}
			continue
		}
		return err
	}
}

func (c *Client) Lane(key int) API {
	if key < 0 {
		key = ^key
	}
	return API{lane{c, key}}
}

type lane struct {
	c   *Client
	key int
}

func (l lane) Call(ctx context.Context, method string, params, out any) error {
	return l.c.call(ctx, l.key, method, params, out)
}
