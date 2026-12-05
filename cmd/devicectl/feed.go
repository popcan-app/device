package main

import (
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"github.com/popcan-app/device/proto"
)

func feedCamera(addr string, args []string) error {
	fs := flag.NewFlagSet("camera", flag.ContinueOnError)
	camera := fs.String("camera", "both", "back, front or both")
	fps := fs.Float64("fps", 10, "frames a second")
	duration := fs.Duration("duration", 0, "stop after this long (0: until interrupted)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 || *fps <= 0 {
		return errors.New("camera needs a positive -fps and at least one JPEG or PNG file")
	}
	var frames [][]byte
	for _, f := range fs.Args() {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		frames = append(frames, b)
	}
	w, err := proto.OpenCameraFeed(context.Background(), dialer(addr), proto.CameraFeed{Camera: *camera, Format: "jpeg"})
	if err != nil {
		return fmt.Errorf("feed refused: %w", deviceErr(err))
	}
	defer w.Close()
	return writeFrames(w, frames, time.Duration(float64(time.Second) / *fps), *duration)
}

func writeFrames(w *proto.CameraFeedWriter, frames [][]byte, every, duration time.Duration) error {
	start := time.Now()
	for i := 0; duration == 0 || time.Since(start) < duration; i++ {
		if err := w.WriteFrame(frames[i%len(frames)]); err != nil {
			return err
		}
		time.Sleep(time.Until(start.Add(time.Duration(i+1) * every)))
	}
	return nil
}

func feedMicrophone(addr string, args []string) error {
	fs := flag.NewFlagSet("microphone", flag.ContinueOnError)
	tone := fs.Float64("tone", 440, "a sine of this frequency when no file is given")
	channels := fs.Int("channels", 1, "channels of the file: 1 or 2")
	duration := fs.Duration("duration", 10*time.Second, "how long to play the tone")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var src io.Reader
	if fs.NArg() > 0 {
		f, err := os.Open(fs.Arg(0))
		if err != nil {
			return err
		}
		defer f.Close()
		src = f
	} else {
		*channels = 1
		src = sine(*tone, *duration)
	}
	conn, err := proto.OpenMicrophone(context.Background(), dialer(addr), proto.MicrophoneFormat{Format: "s16le", Rate: 48000, Channels: *channels})
	if err != nil {
		return fmt.Errorf("feed refused: %w", deviceErr(err))
	}
	defer conn.Close()
	return pace(conn, src, 48000*2**channels)
}

func sine(freq float64, d time.Duration) io.Reader {
	n := int(d.Seconds() * 48000)
	b := make([]byte, n*2)
	for i := range n {
		v := int16(0.5 * math.MaxInt16 * math.Sin(2*math.Pi*freq*float64(i)/48000))
		binary.LittleEndian.PutUint16(b[i*2:], uint16(v))
	}
	return strings.NewReader(string(b))
}

func pace(w io.Writer, r io.Reader, bytesPerSecond int) error {
	chunk := make([]byte, bytesPerSecond/50)
	start := time.Now()
	sent := 0
	for {
		n, err := io.ReadFull(r, chunk)
		if n > 0 {
			if _, werr := w.Write(chunk[:n]); werr != nil {
				return werr
			}
			sent += n
			time.Sleep(time.Until(start.Add(time.Duration(float64(sent) / float64(bytesPerSecond) * float64(time.Second)))))
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
