package proto_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"github.com/popcan-app/device/proto/prototest"
)

func TestScreenFrames(t *testing.T) {
	st := prototest.Default()
	st.Screen = []byte{0, 0, 0, 1, 0x67, 0x42, 0, 0, 0, 1, 0x65}
	srv, c := dial(t, st)
	x := ctx(t)
	if !c.Hello().Has(proto.FeatureScreenFrames) {
		t.Fatal("no feature")
	}
	s, err := c.OpenScreen(x, proto.ScreenRequest{Framing: proto.FramingLength})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if b, err := s.Frame(); err != nil || !bytes.Equal(b, st.Screen) {
		t.Fatalf("frame %x %v", b, err)
	}
	if err := s.BitRate(300_000); err != nil {
		t.Fatal(err)
	}
	for srv.ScreenBitRate() != 300_000 {
		if x.Err() != nil {
			t.Fatal("the bit rate never changed")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := c.OpenScreen(x, proto.ScreenRequest{Framing: "other"}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("unknown framing: %v", err)
	}
}

func readFrame(t *testing.T, wire []byte) ([]byte, error) {
	t.Helper()
	d := proto.DialerFunc(func(context.Context, string) (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			if _, err := bufio.NewReader(b).ReadBytes('\n'); err != nil {
				return
			}
			_, _ = b.Write([]byte(`{"ok":true,"width":8,"height":8,"codec":"h264","format":"annexb","framing":"length"}` + "\n"))
			_, _ = b.Write(wire)
		}()
		return a, nil
	})
	s, err := proto.OpenScreen(ctx(t), d, proto.ScreenRequest{Framing: proto.FramingLength})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	return s.Frame()
}

func TestScreenFramesHostile(t *testing.T) {
	for _, n := range []uint32{0, proto.MaxFrameSize + 1, 1<<32 - 1} {
		if _, err := readFrame(t, binary.BigEndian.AppendUint32(nil, n)); !errors.Is(err, proto.ErrProtocol) {
			t.Errorf("length %d: %v", n, err)
		}
	}
	if _, err := readFrame(t, []byte{0, 0, 0, 9, 1, 2}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a cut frame: %v", err)
	}
}
