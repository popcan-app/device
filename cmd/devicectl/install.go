package main

import (
	"archive/zip"
	"context"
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

const (
	maxUpload     = 4 << 30
	maxReplyLine  = 4096
	installWait   = 10 * time.Minute
	uploadIDLimit = 64
)

type installOptions struct {
	packages  string
	splits    string
	grant     bool
	replace   bool
	downgrade bool
	target    string
	files     []string
}

func parseInstall(args []string) (installOptions, error) {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	o := installOptions{}
	fs.StringVar(&o.packages, "packages", "127.0.0.1:7103", "forwarded upload socket (localabstract:popcan.packages)")
	fs.StringVar(&o.splits, "splits", "device", "device: the splits this device needs; all: every APK in the bundle")
	fs.BoolVar(&o.grant, "grant", true, "grant every runtime permission the app requests")
	fs.BoolVar(&o.replace, "replace", true, "replace an installed version")
	fs.BoolVar(&o.downgrade, "downgrade", false, "allow a lower versionCode than the installed one")
	fs.StringVar(&o.target, "target", "user", "user: a normal app; system: a system package, installed at the next boot")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if o.splits != "device" && o.splits != "all" {
		return o, errors.New("-splits must be device or all")
	}
	if o.target != "user" && o.target != "system" {
		return o, errors.New("-target must be user or system")
	}
	o.files = fs.Args()
	if len(o.files) == 0 {
		return o, errors.New("install needs an APK, XAPK, APKS or APKM file, or the APKs of one package")
	}
	return o, nil
}

// sniff names the format the device will detect: apk, xapk, apkm or apks.
func sniff(r io.ReaderAt, size int64) (string, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return "", errors.New("not an APK or a bundle (not a ZIP archive)")
	}
	kind, apks := "", false
	for _, f := range z.File {
		switch {
		case f.Name == "AndroidManifest.xml":
			return "apk", nil
		case f.Name == "manifest.json":
			kind = "xapk"
		case f.Name == "info.json" && kind == "":
			kind = "apkm"
		case strings.HasSuffix(strings.ToLower(f.Name), ".apk"):
			apks = true
		}
	}
	if !apks {
		return "", errors.New("no APK inside")
	}
	if kind == "" {
		kind = "apks"
	}
	return kind, nil
}

func checkKinds(kinds []string) error {
	if len(kinds) < 2 {
		return nil
	}
	for _, k := range kinds {
		if k != "apk" {
			return errors.New("several files must all be APKs of one package")
		}
	}
	return nil
}

func uploadID(i int, path string) string {
	base := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			return r
		}
		return '_'
	}, filepath.Base(path))
	id := fmt.Sprintf("devicectl-%d-%s", i, base)
	if len(id) > uploadIDLimit {
		id = id[:uploadIDLimit]
	}
	return id
}

func upload(addr, id, path string, progress io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() <= 0 || st.Size() > maxUpload {
		return fmt.Errorf("%s: size must be 1 byte to 4 GiB", path)
	}
	r, err := proto.Upload(context.Background(), dialer(addr), proto.UploadHeader{ID: id, Name: filepath.Base(path), Size: st.Size()}, f)
	if errors.Is(err, proto.ErrProtocol) {
		return fmt.Errorf("%s: the device stored something else (id %q, %d bytes, sha256 %s)", path, r.ID, r.Size, r.SHA256)
	}
	if err != nil {
		return fmt.Errorf("upload refused: %w", deviceErr(err))
	}
	fmt.Fprintf(progress, "uploaded %s as %s (%d bytes)\n", path, id, r.Size)
	return nil
}

func uploadAll(o installOptions, progress io.Writer) ([]string, error) {
	kinds := make([]string, 0, len(o.files))
	for _, p := range o.files {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		st, err := f.Stat()
		if err == nil {
			var k string
			k, err = sniff(f, st.Size())
			kinds = append(kinds, k)
		}
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
	}
	if err := checkKinds(kinds); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(o.files))
	for i, p := range o.files {
		id := uploadID(i, p)
		if err := upload(o.packages, id, p, progress); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

type packageEvent struct {
	ID      string `json:"id"`
	Package string `json:"package"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Stage   string `json:"stage"`
	Bytes   int64  `json:"bytes"`
	Total   int64  `json:"total"`
}

func installUploads(send func(string, any) error, next func() (message, error), o installOptions, ids []string, out, progress io.Writer) error {
	params := map[string]any{"uploads": ids, "splits": o.splits, "grant": o.grant, "replace": o.replace, "downgrade": o.downgrade}
	if o.target == "system" {
		params["target"] = "system"
	}
	if err := send("packages.install", params); err != nil {
		return err
	}
	id := ""
	for {
		m, err := next()
		if err != nil {
			return err
		}
		if m.ID != nil && id == "" {
			if m.OK == nil || !*m.OK {
				if m.Error != nil {
					return fmt.Errorf("packages.install: %s: %s", m.Error.Code, m.Error.Message)
				}
				return errors.New("packages.install failed")
			}
			var r struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(m.Result, &r); err != nil || r.ID == "" {
				return errors.New("packages.install: no id in the reply")
			}
			id = r.ID
			continue
		}
		if id == "" || !strings.HasPrefix(m.Event, "packages.") {
			continue
		}
		var e packageEvent
		if err := json.Unmarshal(m.Data, &e); err != nil || e.ID != id {
			continue
		}
		switch m.Event {
		case "packages.progress":
			if e.Total > 0 {
				fmt.Fprintf(progress, "%s %d/%d\n", e.Stage, e.Bytes, e.Total)
			} else {
				fmt.Fprintln(progress, e.Stage)
			}
		case "packages.installed":
			b, _ := json.Marshal(e.Package)
			fmt.Fprintf(out, "installed %s\n", b)
			return nil
		case "packages.failed":
			return fmt.Errorf("install failed: %s: %s", e.Code, e.Message)
		}
	}
}

func call(send func(string, any) error, next func() (message, error), method string, params any, out io.Writer) error {
	if err := send(method, params); err != nil {
		return err
	}
	for {
		m, err := next()
		if err != nil {
			return err
		}
		if m.ID == nil {
			continue
		}
		if m.OK == nil || !*m.OK {
			if m.Error != nil {
				return fmt.Errorf("%s: %s: %s", method, m.Error.Code, m.Error.Message)
			}
			return fmt.Errorf("%s failed", method)
		}
		fmt.Fprintln(out, string(m.Result))
		return nil
	}
}

func parseUninstall(args []string) (map[string]any, error) {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	keep := fs.Bool("keep-data", false, "keep the app's data and cache")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 1 {
		return nil, errors.New("uninstall needs one package name")
	}
	return map[string]any{"package": fs.Arg(0), "keepData": *keep}, nil
}
