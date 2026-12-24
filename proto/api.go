package proto

import (
	"context"
	"encoding/json"
	"time"
)

type Caller interface {
	Call(ctx context.Context, method string, params, out any) error
}

type API struct {
	c Caller
}

func NewAPI(c Caller) API { return API{c} }

func (a API) Caller() Caller { return a.c }

func Bool(v bool) *bool { return &v }

func Int(v int) *int { return &v }

func String(v string) *string { return &v }

type Empty struct{}

type Opt[T any] struct {
	Value T
	Valid bool
	Null  bool
}

func Some[T any](v T) Opt[T] { return Opt[T]{Value: v, Valid: true} }

func Clear[T any]() Opt[T] { return Opt[T]{Valid: true, Null: true} }

func (o Opt[T]) IsZero() bool { return !o.Valid }

func (o Opt[T]) MarshalJSON() ([]byte, error) {
	if o.Null {
		return []byte("null"), nil
	}
	return json.Marshal(o.Value)
}

func (o *Opt[T]) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*o = Clear[T]()
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*o = Some(v)
	return nil
}

type Queued struct {
	Queued bool `json:"queued,omitempty"`
	// Pending says that a touch sent without waiting may still be refused.
	Pending bool `json:"pending,omitempty"`
}

func call[R any](ctx context.Context, a API, method string, params any) (R, error) {
	var out R
	err := a.c.Call(ctx, method, params, &out)
	return out, err
}

func callWait[R any](ctx context.Context, a API, method string, params any, waitMs int) (R, error) {
	if _, ok := ctx.Deadline(); !ok && waitMs > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, max(DefaultCallTimeout, time.Duration(waitMs)*time.Millisecond+10*time.Second))
		defer cancel()
	}
	return call[R](ctx, a, method, params)
}

func (a API) Raw(ctx context.Context, method string, params any) (json.RawMessage, error) {
	var out json.RawMessage
	err := a.c.Call(ctx, method, params, &out)
	return out, err
}

func (a API) Ping(ctx context.Context) (Ping, error) { return call[Ping](ctx, a, "ping", nil) }

type Ping struct {
	Version int `json:"version"`
}
