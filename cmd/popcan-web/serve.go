package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const maxLine = 1 << 20

type request struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type reply struct {
	ID     json.RawMessage `json:"id,omitempty"`
	OK     bool            `json:"ok"`
	Result any             `json:"result,omitempty"`
	Error  *failure        `json:"error,omitempty"`
}

func (o *ops) handle(ctx, here context.Context, line []byte) (out []byte) {
	var req request
	var rep reply
	defer func() {
		if r := recover(); r != nil {
			rep = reply{ID: req.ID, Error: &failure{"internal", fmt.Sprint("panic: ", r)}}
			out = encode(rep)
		}
	}()
	if err := json.Unmarshal(line, &req); err != nil {
		rep.Error = &failure{"bad_request", "not a JSON object"}
		return encode(rep)
	}
	rep.ID = req.ID
	if req.Method == "fetch" {
		ctx = here
	}
	res, err := o.call(ctx, req.Method, req.Params)
	if err != nil {
		var f *failure
		if !errors.As(err, &f) {
			f = &failure{"internal", err.Error()}
		}
		rep.Error = f
	} else {
		rep.OK, rep.Result = true, res
	}
	return encode(rep)
}

func encode(rep reply) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(rep); err != nil {
		return []byte(`{"ok":false,"error":{"code":"internal","message":"encode"}}` + "\n")
	}
	return b.Bytes()
}

// serve answers the requests of a connection in their order. A fetch ends when its caller leaves; anything else runs to its end.
func (o *ops) serve(ctx context.Context, rw io.ReadWriter) {
	ctx, done := context.WithCancel(ctx)
	defer done()
	here, left := context.WithCancel(ctx)
	lines := make(chan []byte)
	go func() {
		defer close(lines)
		defer left()
		sc := bufio.NewScanner(rw)
		sc.Buffer(make([]byte, 64*1024), maxLine)
		for sc.Scan() {
			if len(sc.Bytes()) == 0 {
				continue
			}
			select {
			case lines <- bytes.Clone(sc.Bytes()):
			case <-ctx.Done():
				return
			}
		}
	}()
	for line := range lines {
		if _, err := rw.Write(o.handle(ctx, here, line)); err != nil {
			return
		}
	}
}
