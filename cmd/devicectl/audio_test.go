package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
	"github.com/popcan-app/device/proto/prototest"
)

func TestOggCRC(t *testing.T) {
	if c := oggCRC([]byte("123456789")); c != 0x89a1897f {
		t.Fatalf("crc %08x", c)
	}
}

func TestOpusSamples(t *testing.T) {
	for _, c := range []struct {
		p    []byte
		want int
	}{
		{[]byte{0xfc}, 960},
		{[]byte{0xfd}, 1920},
		{[]byte{0xff, 0x03}, 2880},
		{[]byte{0x08}, 960},
		{[]byte{0x78}, 960},
		{[]byte{0x80}, 120},
		{[]byte{0xff}, 0},
		{nil, 0},
	} {
		if got := opusSamples(c.p); got != c.want {
			t.Errorf("%x: %d, want %d", c.p, got, c.want)
		}
	}
}

type packets []proto.AudioPacket

func (p *packets) NextPacket() (proto.AudioPacket, error) {
	if len(*p) == 0 {
		return proto.AudioPacket{}, proto.ErrClosed
	}
	x := (*p)[0]
	*p = (*p)[1:]
	return x, nil
}

func oggPages(t *testing.T, b []byte) (out [][]byte, granules []int64) {
	t.Helper()
	for len(b) > 0 {
		if len(b) < 27 || string(b[:4]) != "OggS" {
			t.Fatalf("bad page at %d bytes left", len(b))
		}
		n := int(b[26])
		size := 0
		for _, l := range b[27 : 27+n] {
			size += int(l)
		}
		page := bytes.Clone(b[:27+n+size])
		crc := binary.LittleEndian.Uint32(page[22:])
		binary.LittleEndian.PutUint32(page[22:], 0)
		if oggCRC(page) != crc {
			t.Fatalf("page %d crc", len(out))
		}
		out = append(out, page[27+n:])
		granules = append(granules, int64(binary.LittleEndian.Uint64(page[6:])))
		b = b[len(page):]
	}
	return out, granules
}

func TestMuxOgg(t *testing.T) {
	head := []byte("OpusHead\x01\x02\x38\x01\x80\xbb\x00\x00\x00\x00\x00")
	big := bytes.Repeat([]byte{0xfc}, 600)
	src := packets{{PTS: 0, Data: []byte{0xfc, 1}}, {PTS: 20 * time.Millisecond, Data: big}}
	var buf bytes.Buffer
	if err := muxOgg(&buf, head, &src); err != nil {
		t.Fatal(err)
	}
	pages, granules := oggPages(t, buf.Bytes())
	if len(pages) != 4 || !bytes.Equal(pages[0], head) || string(pages[1][:8]) != "OpusTags" || !bytes.Equal(pages[3], big) {
		t.Fatalf("pages %d", len(pages))
	}
	if granules[2] != 312+960 || granules[3] != 312+1920 {
		t.Fatalf("granules %v", granules)
	}
}

func TestAudioCommand(t *testing.T) {
	st := prototest.Default()
	st.AudioPCM = []byte{1, 0, 2, 0, 3, 0, 4, 0, 5}
	st.AudioPackets = [][]byte{{0xfc, 1}, {0xfc, 2}}
	srv := prototest.New(st)
	t.Cleanup(srv.Close)
	addr := serve(t, srv, proto.SocketAudio)
	dir := t.TempDir()
	wav := filepath.Join(dir, "a.wav")
	if err := run(addr, time.Second, []string{"audio", "-duration", "300ms", "-channels", "1", wav}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(wav)
	if err != nil || len(b) != 44+9 || string(b[:4]) != "RIFF" || binary.LittleEndian.Uint32(b[40:]) != 8 || binary.LittleEndian.Uint16(b[22:]) != 1 {
		t.Fatalf("wav %d bytes %v", len(b), err)
	}
	ogg := filepath.Join(dir, "a.ogg")
	if err := run(addr, time.Second, []string{"audio", "-duration", "300ms", ogg}); err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(ogg)
	if err != nil {
		t.Fatal(err)
	}
	if pages, _ := oggPages(t, b); len(pages) != 4 {
		t.Fatalf("ogg pages %d", len(pages))
	}
}
