package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/popcan-app/device/proto"
)

func audio(addr string, args []string) error {
	fs := flag.NewFlagSet("audio", flag.ContinueOnError)
	format := fs.String("format", "", "opus or pcm; by default from the file name (.ogg, .opus: opus; .wav, .pcm, .s16le: pcm)")
	rate := fs.Int("rate", 48000, "sample rate: 8000, 12000, 16000, 24000 or 48000")
	channels := fs.Int("channels", 2, "1 or 2")
	bitrate := fs.Int("bitrate", 0, "Opus bits per second, 0 for the device's default")
	duration := fs.Duration("duration", 10*time.Second, "how long to record")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("audio needs an output file")
	}
	out := fs.Arg(0)
	if *format == "" {
		*format = proto.AudioPCM
		if strings.HasSuffix(out, ".ogg") || strings.HasSuffix(out, ".opus") {
			*format = proto.AudioOpus
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), *duration)
	defer cancel()
	st, err := proto.OpenAudio(ctx, dialer(addr), proto.AudioRequest{Format: *format, SampleRate: *rate, Channels: *channels, Bitrate: *bitrate})
	if err != nil {
		return deviceErr(err)
	}
	defer st.Close()
	go func() {
		<-ctx.Done()
		_ = st.Close()
	}()
	b, _ := json.Marshal(st.Header)
	fmt.Fprintln(os.Stderr, string(b))
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	if st.Header.Format == proto.AudioOpus {
		err = muxOgg(f, st.Header.OpusHead, st)
	} else if strings.HasSuffix(out, ".wav") {
		err = writeWAV(f, st, st.Header.SampleRate, st.Header.Channels)
	} else {
		_, err = io.Copy(f, st)
	}
	if ctx.Err() != nil {
		err = nil
	}
	return err
}

func writeWAV(f io.WriteSeeker, r io.Reader, rate, channels int) error {
	hdr := wavHeader(rate, channels, 0)
	if _, err := f.Write(hdr); err != nil {
		return err
	}
	n, err := io.Copy(f, r)
	n -= n % int64(2*channels)
	if _, serr := f.Seek(0, io.SeekStart); serr != nil {
		return serr
	}
	if _, werr := f.Write(wavHeader(rate, channels, uint32(n))); werr != nil {
		return werr
	}
	return err
}

func wavHeader(rate, channels int, size uint32) []byte {
	b := make([]byte, 44)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], 36+size)
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], uint16(channels))
	binary.LittleEndian.PutUint32(b[24:], uint32(rate))
	binary.LittleEndian.PutUint32(b[28:], uint32(rate*channels*2))
	binary.LittleEndian.PutUint16(b[32:], uint16(channels*2))
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], size)
	return b
}

type packetSource interface {
	NextPacket() (proto.AudioPacket, error)
}

func muxOgg(w io.Writer, head []byte, src packetSource) error {
	o := &oggWriter{w: w, serial: 0x706f7063}
	if err := o.page(head, 0, 0x02); err != nil {
		return err
	}
	tags := []byte("OpusTags\x06\x00\x00\x00popcan\x00\x00\x00\x00")
	if err := o.page(tags, 0, 0); err != nil {
		return err
	}
	preSkip := int64(binary.LittleEndian.Uint16(head[10:12]))
	for {
		p, err := src.NextPacket()
		if err != nil {
			return nil
		}
		end := preSkip + p.PTS.Microseconds()*48/1000 + int64(opusSamples(p.Data))
		if err := o.page(p.Data, end, 0); err != nil {
			return err
		}
	}
}

func opusSamples(p []byte) int {
	if len(p) == 0 {
		return 0
	}
	toc := p[0]
	cfg := int(toc >> 3)
	var per int
	switch {
	case cfg < 12:
		per = []int{480, 960, 1920, 2880}[cfg%4]
	case cfg < 16:
		per = []int{480, 960}[cfg%2]
	default:
		per = []int{120, 240, 480, 960}[cfg%4]
	}
	switch toc & 3 {
	case 0:
		return per
	case 1, 2:
		return 2 * per
	default:
		if len(p) < 2 {
			return 0
		}
		return int(p[1]&0x3f) * per
	}
}

type oggWriter struct {
	w      io.Writer
	serial uint32
	seq    uint32
}

func (o *oggWriter) page(data []byte, granule int64, flags byte) error {
	if len(data) > 255*255-1 {
		return errors.New("ogg: packet too large")
	}
	var lacing []byte
	for n := len(data); ; n -= 255 {
		if n < 255 {
			lacing = append(lacing, byte(n))
			break
		}
		lacing = append(lacing, 255)
	}
	h := make([]byte, 27, 27+len(lacing)+len(data))
	copy(h, "OggS")
	h[5] = flags
	binary.LittleEndian.PutUint64(h[6:], uint64(granule))
	binary.LittleEndian.PutUint32(h[14:], o.serial)
	binary.LittleEndian.PutUint32(h[18:], o.seq)
	h[26] = byte(len(lacing))
	h = append(append(h, lacing...), data...)
	binary.LittleEndian.PutUint32(h[22:], oggCRC(h))
	o.seq++
	_, err := o.w.Write(h)
	return err
}

var oggTable = func() [256]uint32 {
	var t [256]uint32
	for i := range t {
		r := uint32(i) << 24
		for range 8 {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04c11db7
			} else {
				r <<= 1
			}
		}
		t[i] = r
	}
	return t
}()

func oggCRC(b []byte) uint32 {
	var c uint32
	for _, x := range b {
		c = c<<8 ^ oggTable[byte(c>>24)^x]
	}
	return c
}
