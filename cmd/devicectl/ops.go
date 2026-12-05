package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/popcan-app/device/proto"
)

func deviceErr(err error) error {
	if e, ok := errors.AsType[*proto.Error](err); ok {
		if e.Message != "" {
			return fmt.Errorf("%s: %s", e.Code, e.Message)
		}
		return errors.New(e.Code)
	}
	return err
}

func printJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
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
	ctx, cancel := context.WithTimeout(context.Background(), *duration)
	defer cancel()
	st, err := proto.OpenScreen(ctx, dialer(addr), proto.ScreenRequest{Display: *display, MaxSize: *maxSize, BitRate: *bitRate, MaxFps: *maxFps})
	if err != nil {
		return deviceErr(err)
	}
	defer st.Close()
	b, _ := json.Marshal(st.Header)
	fmt.Fprintln(os.Stderr, string(b))
	f, err := os.Create(fs.Arg(0))
	if err != nil {
		return err
	}
	defer f.Close()
	if *every > 0 {
		go func() {
			t := time.NewTicker(*every)
			defer t.Stop()
			for range t.C {
				if st.Keyframe() != nil {
					return
				}
			}
		}()
	}
	n, err := io.Copy(f, st)
	if ctx.Err() != nil {
		err = nil
	}
	fmt.Fprintf(os.Stderr, "%d bytes\n", n)
	return err
}

func pull(addr string, args []string) error {
	if len(args) != 2 {
		return errors.New("pull needs a device path and a local file")
	}
	r, err := proto.ReadFile(context.Background(), dialer(addr), proto.FileRead{Path: args[0]})
	if err != nil {
		return deviceErr(err)
	}
	defer r.Close()
	f, err := os.Create(args[1])
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum), r)
	if err != nil {
		return fmt.Errorf("after %d of %d bytes: %w", n, r.Header.Size, err)
	}
	return printJSON(map[string]any{"size": n, "sha256": hex.EncodeToString(sum.Sum(nil))})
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
	w, err := proto.WriteFile(context.Background(), dialer(addr), proto.FileWrite{Path: args[1], Size: st.Size()}, f)
	if err != nil {
		return deviceErr(err)
	}
	return printJSON(w)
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
	l, err := proto.FollowLogs(context.Background(), dialer(addr), proto.LogFollow{
		LogFilter: proto.LogFilter{Package: *pkg, Level: *level, Tag: *tag, Since: *since},
		Tail:      *tail,
	})
	if err != nil {
		return deviceErr(err)
	}
	defer l.Close()
	for {
		e, err := l.Next()
		if errors.Is(err, proto.ErrClosed) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := printJSON(e); err != nil {
			return err
		}
	}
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
	var p []string
	if *parts != "" {
		p = strings.Split(*parts, ",")
	}
	if op == "export" {
		r, err := proto.ExportAppData(context.Background(), dialer(addr), proto.AppDataExport{Package: fs.Arg(0), Parts: p, Cache: *cache})
		if err != nil {
			return deviceErr(err)
		}
		defer r.Close()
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
	r, err := proto.ImportAppData(context.Background(), dialer(addr), proto.AppDataImport{Package: fs.Arg(0), Size: st.Size(), Parts: p}, f)
	if err != nil {
		return deviceErr(err)
	}
	return printJSON(r)
}

func exportPackage(addr string, args []string) error {
	if len(args) != 2 {
		return errors.New("export needs a package and a local directory")
	}
	e, err := proto.ExportPackage(context.Background(), dialer(addr), proto.PackageRef{Package: args[0]})
	if err != nil {
		return deviceErr(err)
	}
	defer e.Close()
	if err := os.MkdirAll(args[1], 0o755); err != nil {
		return err
	}
	for {
		f, r, err := e.Next()
		if errors.Is(err, io.EOF) {
			return printJSON(e.Header)
		}
		if err != nil {
			return deviceErr(err)
		}
		if err := writeExported(filepath.Join(args[1], f.Name), r); err != nil {
			return err
		}
	}
}

func writeExported(path string, r io.Reader) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
