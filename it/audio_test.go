//go:build it && linux

package it

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

type pcmCapture struct {
	rate, channels int
	mu             sync.Mutex
	data           []byte
	err            error
}

func (c *pcmCapture) run(st *proto.AudioStream) {
	buf := make([]byte, 8192)
	for {
		n, err := st.Read(buf)
		c.mu.Lock()
		c.data = append(c.data, buf[:n]...)
		if err != nil {
			c.err = err
		}
		c.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func (c *pcmCapture) bytes() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.data)
}

func (c *pcmCapture) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	frame := 2 * c.channels
	c.data = c.data[len(c.data)/frame*frame:]
}

func (c *pcmCapture) toneWindows(freq float64) (tone, windows int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	frame := 2 * c.channels
	samples := make([]float64, len(c.data)/frame)
	for i := range samples {
		samples[i] = float64(int16(binary.LittleEndian.Uint16(c.data[i*frame:])))
	}
	win := c.rate / 10
	for off := 0; off+win <= len(samples); off += win {
		windows++
		if hasTone(samples[off:off+win], float64(c.rate), freq) {
			tone++
		}
	}
	return tone, windows
}

func hasTone(x []float64, rate, freq float64) bool {
	var energy float64
	for _, v := range x {
		energy += v * v
	}
	if math.Sqrt(energy/float64(len(x))) < 1000 {
		return false
	}
	w := 2 * math.Pi * freq / rate
	coeff := 2 * math.Cos(w)
	var s1, s2 float64
	for _, v := range x {
		s1, s2 = v+coeff*s1-s2, s1
	}
	power := s1*s1 + s2*s2 - coeff*s1*s2
	return 2*power/float64(len(x)) > 0.8*energy
}

type opusCapture struct {
	mu      sync.Mutex
	packets []proto.AudioPacket
	err     error
}

func (c *opusCapture) run(st *proto.AudioStream) {
	for {
		p, err := st.NextPacket()
		c.mu.Lock()
		if err != nil {
			c.err = err
			c.mu.Unlock()
			return
		}
		c.packets = append(c.packets, p)
		c.mu.Unlock()
	}
}

func (c *opusCapture) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.packets = nil
}

func TestAudioOut(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	if err := dev.Hello().Require(proto.FeatureAudioOut); err != nil {
		t.Fatal(err)
	}
	screen, err := dev.OpenScreen(ctx, proto.ScreenRequest{Display: 0, MaxSize: 720, MaxFps: 30})
	if err != nil {
		t.Fatalf("screen: %v", err)
	}
	defer screen.Close()
	go func() { _, _ = io.Copy(io.Discard, screen) }()

	if _, err := dev.OpenAudio(ctx, proto.AudioRequest{Format: proto.AudioPCM, SampleRate: 44100}); !proto.IsCode(err, proto.CodeBadParams) {
		t.Fatalf("44100: %v", err)
	}
	full := &pcmCapture{rate: 48000, channels: 2}
	low := &pcmCapture{rate: 16000, channels: 1}
	var streams []*proto.AudioStream
	defer func() {
		for _, s := range streams {
			_ = s.Close()
		}
	}()
	for _, c := range []*pcmCapture{full, low} {
		st, err := dev.OpenAudio(ctx, proto.AudioRequest{Format: proto.AudioPCM, SampleRate: c.rate, Channels: c.channels})
		if err != nil {
			t.Fatalf("pcm %d/%d: %v", c.rate, c.channels, err)
		}
		if st.Header.Encoding != "s16le" || st.Header.SampleRate != c.rate || st.Header.Channels != c.channels {
			t.Fatalf("pcm header %+v", st.Header)
		}
		streams = append(streams, st)
		go c.run(st)
	}
	opus := &opusCapture{}
	ost, err := dev.OpenAudio(ctx, proto.AudioRequest{Format: proto.AudioOpus, Bitrate: 128000})
	if err != nil {
		t.Fatalf("opus: %v", err)
	}
	streams = append(streams, ost)
	if ost.Header.Channels != 2 || ost.Header.SampleRate != 48000 || string(ost.Header.OpusHead[:8]) != "OpusHead" {
		t.Fatalf("opus header %+v", ost.Header)
	}
	go opus.run(ost)

	fourth, err := dev.OpenAudio(ctx, proto.AudioRequest{Format: proto.AudioPCM})
	if err != nil {
		t.Fatalf("fourth client: %v", err)
	}
	if _, err := dev.OpenAudio(ctx, proto.AudioRequest{Format: proto.AudioPCM}); !proto.IsCode(err, proto.CodeBusy) {
		t.Fatalf("fifth client: %v", err)
	}
	_ = fourth.Close()

	time.Sleep(time.Second)
	if n := full.bytes(); n < 48000*4/2 {
		t.Fatalf("silence: %d bytes in a second", n)
	}
	var measured []string
	for try := 1; ; try++ {
		since := time.Now().UnixMilli() - 1000
		id := probe(t, 0, url.Values{"tone": {"1000"}, "seconds": {"3"}, "capture": {"none"}})
		probeLog(t, since, func(s string) bool { return s == "PROBE tone "+id+" done" }, 30*time.Second)
		time.Sleep(500 * time.Millisecond)

		broken, wrong := false, false
		for _, c := range []*pcmCapture{full, low} {
			tone, windows := c.toneWindows(1000)
			broken = broken || tone < 20
			wrong = wrong || c.err != nil || tone > windows-5
			measured = append(measured, fmt.Sprintf("try %d, pcm %d Hz %d ch: %d of %d windows hold 1 kHz, %v", try, c.rate, c.channels, tone, windows, c.err))
		}
		if wrong || broken && try == 2 {
			t.Errorf("of the 30 windows of the tone at least 20 have to be clean:\n%s", strings.Join(measured, "\n"))
		} else if broken {
			full.reset()
			low.reset()
			opus.reset()
			time.Sleep(time.Second)
			continue
		}
		break
	}
	t.Log(strings.Join(measured, "\n"))
	opus.mu.Lock()
	defer opus.mu.Unlock()
	if opus.err != nil || len(opus.packets) < 150 {
		t.Fatalf("opus: %d packets: %v", len(opus.packets), opus.err)
	}
	var quiet, loud int
	for i, p := range opus.packets {
		if i > 0 && p.PTS <= opus.packets[i-1].PTS {
			t.Fatalf("opus pts %v after %v", p.PTS, opus.packets[i-1].PTS)
		}
		if len(p.Data) > 100 {
			loud++
		} else {
			quiet++
		}
	}
	t.Logf("opus: %d packets, %d loud, %d quiet, last pts %v", len(opus.packets), loud, quiet, opus.packets[len(opus.packets)-1].PTS)
	if loud < 100 || quiet < 20 {
		t.Errorf("opus: %d loud and %d quiet packets", loud, quiet)
	}
}
