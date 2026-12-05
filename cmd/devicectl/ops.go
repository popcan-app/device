package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

func dial(addr string) (net.Conn, error) {
	if strings.HasPrefix(addr, "@") {
		return net.DialTimeout("unix", addr, 5*time.Second)
	}
	return net.DialTimeout("tcp", addr, 5*time.Second)
}

type header struct {
	OK    bool `json:"ok"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func readHeader(r *bufio.Reader) ([]byte, error) {
	line, err := r.ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("no reply: %w", err)
	}
	var h header
	if err := json.Unmarshal(line, &h); err != nil {
		return nil, fmt.Errorf("bad reply %q", line)
	}
	if !h.OK {
		if h.Error != nil {
			return line, fmt.Errorf("%s: %s", h.Error.Code, h.Error.Message)
		}
		return line, errors.New("refused")
	}
	return line, nil
}

func open(addr string, req any) (net.Conn, *bufio.Reader, []byte, error) {
	conn, err := dial(addr)
	if err != nil {
		return nil, nil, nil, err
	}
	b, _ := json.Marshal(req)
	if _, err := conn.Write(append(b, '\n')); err != nil {
		conn.Close()
		return nil, nil, nil, err
	}
	r := bufio.NewReaderSize(conn, 1<<16)
	line, err := readHeader(r)
	if err != nil {
		conn.Close()
		return nil, nil, nil, err
	}
	return conn, r, line, nil
}

func screen(addr string, args []string) error {
	fs := flag.NewFlagSet("screen", flag.ContinueOnError)
	display := fs.Int("display", 0, "display id")
	maxSize := fs.Int("max-size", 0, "longest side in pixels, 0 for the display's own")
	bitRate := fs.Int("bit-rate", 8000000, "bits per second")
	maxFps := fs.Int("max-fps", 60, "frames per second at most")
	duration := fs.Duration("duration", 10*time.Second, "how long to record")
	every := fs.Duration("keyframe-every", 0, "ask for a keyframe this often")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("screen needs an output file")
	}
	conn, r, line, err := open(addr, map[string]any{"display": *display, "maxSize": *maxSize, "bitRate": *bitRate, "maxFps": *maxFps})
	if err != nil {
		return err
	}
	defer conn.Close()
	fmt.Fprint(os.Stderr, string(line))
	f, err := os.Create(fs.Arg(0))
	if err != nil {
		return err
	}
	defer f.Close()
	_ = conn.SetReadDeadline(time.Now().Add(*duration))
	if *every > 0 {
		go func() {
			for range time.Tick(*every) {
				if _, err := conn.Write([]byte("{\"keyframe\":true}\n")); err != nil {
					return
				}
			}
		}()
	}
	n, err := io.Copy(f, r)
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		err = nil
	}
	fmt.Fprintf(os.Stderr, "%d bytes\n", n)
	return err
}

func pull(addr string, args []string) error {
	if len(args) != 2 {
		return errors.New("pull needs a device path and a local file")
	}
	conn, r, line, err := open(addr, map[string]any{"op": "read", "path": args[0]})
	if err != nil {
		return err
	}
	defer conn.Close()
	var h struct {
		Size int64 `json:"size"`
	}
	_ = json.Unmarshal(line, &h)
	f, err := os.Create(args[1])
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.CopyN(io.MultiWriter(f, sum), r, h.Size)
	if err != nil {
		return fmt.Errorf("after %d of %d bytes: %w", n, h.Size, err)
	}
	fmt.Printf("{\"size\":%d,\"sha256\":%q}\n", n, hex.EncodeToString(sum.Sum(nil)))
	return nil
}

func push(addr string, args []string) error {
	if len(args) != 2 {
		return errors.New("push needs a local file and a device path")
	}
	f, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	conn, r, _, err := open(addr, map[string]any{"op": "write", "path": args[1], "size": st.Size()})
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := io.Copy(conn, f); err != nil {
		return err
	}
	line, err := readHeader(r)
	if err != nil {
		return err
	}
	fmt.Print(string(line))
	return nil
}

func logs(addr string, args []string) error {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	pkg := fs.String("package", "", "only this app's lines")
	level := fs.String("level", "", "lowest level: V, D, I, W, E, F")
	tag := fs.String("tag", "", "only this tag")
	tail := fs.Int("tail", 0, "start with this many recent lines")
	since := fs.Int64("since", 0, "start at this time, ms since the epoch")
	if err := fs.Parse(args); err != nil {
		return err
	}
	req := map[string]any{}
	if *pkg != "" {
		req["package"] = *pkg
	}
	if *level != "" {
		req["level"] = *level
	}
	if *tag != "" {
		req["tag"] = *tag
	}
	if *tail > 0 {
		req["tail"] = *tail
	}
	if *since > 0 {
		req["since"] = *since
	}
	conn, r, _, err := open(addr, req)
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = io.Copy(os.Stdout, r)
	return err
}

func appdata(addr string, args []string) error {
	if len(args) == 0 || (args[0] != "export" && args[0] != "import") {
		return errors.New("appdata needs export or import")
	}
	op := args[0]
	fs := flag.NewFlagSet("appdata", flag.ContinueOnError)
	parts := fs.String("parts", "", "comma-separated: data, user_de, external, obb")
	cache := fs.Bool("cache", false, "export cache and code_cache too")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return fmt.Errorf("appdata %s needs a package and a file", op)
	}
	req := map[string]any{"op": op, "package": fs.Arg(0)}
	if *parts != "" {
		req["parts"] = strings.Split(*parts, ",")
	}
	if op == "export" {
		req["cache"] = *cache
		conn, r, _, err := open(addr, req)
		if err != nil {
			return err
		}
		defer conn.Close()
		f, err := os.Create(fs.Arg(1))
		if err != nil {
			return err
		}
		defer f.Close()
		n, err := io.Copy(f, r)
		fmt.Fprintf(os.Stderr, "%d bytes\n", n)
		return err
	}
	f, err := os.Open(fs.Arg(1))
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	req["size"] = st.Size()
	conn, r, _, err := open(addr, req)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := io.Copy(conn, f); err != nil {
		return err
	}
	line, err := readHeader(r)
	if err != nil {
		return err
	}
	fmt.Print(string(line))
	return nil
}
