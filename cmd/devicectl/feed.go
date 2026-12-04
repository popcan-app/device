package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"strings"
	"time"
)

func dialFeed(addr string, header map[string]any) (net.Conn, error) {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	h, _ := json.Marshal(header)
	if _, err := conn.Write(append(h, '\n')); err != nil {
		conn.Close()
		return nil, err
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("feed reply: %w", err)
	}
	var r struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(line), &r); err != nil || !r.OK {
		conn.Close()
		return nil, fmt.Errorf("feed refused: %s", strings.TrimSpace(line))
	}
	_ = conn.SetReadDeadline(time.Time{})
	return conn, nil
}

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
	conn, err := dialFeed(addr, map[string]any{"camera": *camera, "format": "jpeg"})
	if err != nil {
		return err
	}
	defer conn.Close()
	return writeFrames(conn, frames, time.Duration(float64(time.Second) / *fps), *duration)
}

func writeFrames(w io.Writer, frames [][]byte, every, duration time.Duration) error {
	start := time.Now()
	for i := 0; duration == 0 || time.Since(start) < duration; i++ {
		f := frames[i%len(frames)]
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(f)))
		if _, err := w.Write(append(n[:], f...)); err != nil {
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
	conn, err := dialFeed(addr, map[string]any{"format": "s16le", "rate": 48000, "channels": *channels})
	if err != nil {
		return err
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
