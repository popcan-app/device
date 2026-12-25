package proto_test

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"github.com/popcan-app/device/proto/prototest"
)

type unevenDialer struct {
	proto.Dialer
	slow  int32
	dials atomic.Int32
}

func (d *unevenDialer) Dial(ctx context.Context, socket string) (net.Conn, error) {
	if d.dials.Add(1) == d.slow {
		time.Sleep(50 * time.Millisecond)
	}
	return d.Dialer.Dial(ctx, socket)
}

func TestAClientThatIsReadyMissesNoEvent(t *testing.T) {
	for n := range 4 {
		srv := prototest.New(prototest.Default())
		c, err := proto.Dial(ctx(t), &unevenDialer{Dialer: srv.Dialer(), slow: int32(n%2 + 1)}, proto.Options{Conns: 2})
		if err != nil {
			t.Fatal(err)
		}
		sub := c.Subscribe(4, proto.EventServicesChanged)
		srv.Emit(proto.EventServicesChanged, map[string]any{})
		select {
		case <-sub.C:
		case <-time.After(2 * time.Second):
			t.Error("the event was lost")
		}
		c.Close()
		srv.Close()
		if t.Failed() {
			return
		}
	}
}
