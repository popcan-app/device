package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func zipOf(t testing.TB, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, n := range names {
		f, err := w.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte("x"))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestSniff(t *testing.T) {
	tests := []struct {
		name    string
		data    []byte
		want    string
		wantErr string
	}{
		{"apk", zipOf(t, "AndroidManifest.xml", "classes.dex"), "apk", ""},
		{"xapk", zipOf(t, "manifest.json", "com.example.app.apk", "config.arm64_v8a.apk", "Android/obb/com.example.app/main.1.com.example.app.obb"), "xapk", ""},
		{"apkm", zipOf(t, "info.json", "base.apk", "split_config.en.apk"), "apkm", ""},
		{"bundletool", zipOf(t, "toc.pb", "splits/base-master.apk", "splits/base-arm64_v8a.apk"), "apks", ""},
		{"sai", zipOf(t, "base.apk", "split_config.xxhdpi.apk"), "apks", ""},
		{"xapk wins over info.json", zipOf(t, "info.json", "manifest.json", "a.apk"), "xapk", ""},
		{"no apk", zipOf(t, "manifest.json", "icon.png"), "", "no APK inside"},
		{"empty zip", zipOf(t), "", "no APK inside"},
		{"not a zip", []byte("MZ not a zip at all"), "", "not a ZIP"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sniff(bytes.NewReader(tt.data), int64(len(tt.data)))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestCheckKinds(t *testing.T) {
	tests := []struct {
		kinds []string
		ok    bool
	}{
		{nil, true},
		{[]string{"xapk"}, true},
		{[]string{"apk", "apk"}, true},
		{[]string{"apk", "apks"}, false},
		{[]string{"xapk", "xapk"}, false},
	}
	for _, tt := range tests {
		if err := checkKinds(tt.kinds); (err == nil) != tt.ok {
			t.Errorf("%v: err = %v", tt.kinds, err)
		}
	}
}

func TestUploadID(t *testing.T) {
	tests := []struct {
		i    int
		path string
		want string
	}{
		{0, "/tmp/app.apk", "devicectl-0-app.apk"},
		{2, "игра (1).xapk", "devicectl-2-______1_.xapk"},
		{1, strings.Repeat("a", 100) + ".apk", "devicectl-1-" + strings.Repeat("a", 52)},
	}
	for _, tt := range tests {
		got := uploadID(tt.i, tt.path)
		if got != tt.want {
			t.Errorf("uploadID(%d, %q) = %q, want %q", tt.i, tt.path, got, tt.want)
		}
		for _, r := range got {
			if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-", r) || len(got) > 64 {
				t.Errorf("%q is not a valid id", got)
			}
		}
	}
}

func TestDecodeUploadReply(t *testing.T) {
	tests := []struct {
		line    string
		wantErr string
	}{
		{`{"ok":true}`, ""},
		{`{"ok":true,"id":"a","size":3,"sha256":"00"}`, ""},
		{`{"ok":false,"error":{"code":"storage","message":"not enough free space"}}`, "storage"},
		{`{"ok":false}`, "refused"},
		{`not json`, "not JSON"},
		{`{"ok":true,"pad":"` + strings.Repeat("x", maxReplyLine) + `"}`, "too long"},
	}
	for _, tt := range tests {
		_, err := decodeUploadReply([]byte(tt.line))
		if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
			t.Errorf("%.40s: err = %v, want %q", tt.line, err, tt.wantErr)
		}
	}
}

type fakeUpload struct {
	header map[string]any
	body   []byte
}

func fakePackages(t *testing.T, first string, corrupt bool) (string, chan fakeUpload) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan fakeUpload, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			in := bufio.NewReader(c)
			line, _ := in.ReadString('\n')
			var h map[string]any
			_ = json.Unmarshal([]byte(line), &h)
			_, _ = c.Write([]byte(first + "\n"))
			if !strings.Contains(first, `"ok":true`) {
				got <- fakeUpload{header: h}
				c.Close()
				continue
			}
			size, _ := h["size"].(float64)
			body := make([]byte, int(size))
			_, _ = io.ReadFull(in, body)
			sum := sha256.Sum256(body)
			if corrupt {
				sum[0] ^= 1
			}
			reply, _ := json.Marshal(map[string]any{"ok": true, "id": h["id"], "size": len(body), "sha256": hex.EncodeToString(sum[:])})
			_, _ = c.Write(append(reply, '\n'))
			got <- fakeUpload{header: h, body: body}
			c.Close()
		}
	}()
	return ln.Addr().String(), got
}

func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestUpload(t *testing.T) {
	apk := zipOf(t, "AndroidManifest.xml")
	path := writeFile(t, "app.apk", apk)
	tests := []struct {
		name    string
		first   string
		corrupt bool
		wantErr string
	}{
		{"ok", `{"ok":true}`, false, ""},
		{"checksum mismatch", `{"ok":true}`, true, "stored something else"},
		{"refused", `{"ok":false,"error":{"code":"storage","message":"full"}}`, false, "storage"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr, got := fakePackages(t, tt.first, tt.corrupt)
			var out bytes.Buffer
			err := upload(addr, "u1", path, &out)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			u := <-got
			if u.header["id"] != "u1" || u.header["name"] != "app.apk" || u.header["size"] != float64(len(apk)) || !bytes.Equal(u.body, apk) {
				t.Fatalf("upload %v, %d bytes", u.header, len(u.body))
			}
		})
	}
}

func TestInstallUploads(t *testing.T) {
	tests := []struct {
		name    string
		in      []message
		wantErr string
		wantOut string
	}{
		{"installed", []message{
			event("packages.progress", `{"id":"early","stage":"writing"}`),
			reply(1, true, `{"id":"a"}`),
			event("packages.progress", `{"id":"a","stage":"writing","bytes":5,"total":10}`),
			event("packages.installed", `{"id":"other","package":"com.example.other"}`),
			event("packages.installed", `{"id":"a","package":"com.example.app"}`),
		}, "", `installed "com.example.app"`},
		{"failed", []message{
			reply(1, true, `{"id":"a"}`),
			event("packages.failed", `{"id":"a","package":"com.example.app","code":"signature","message":"another certificate"}`),
		}, "signature", ""},
		{"refused", []message{
			{ID: ptr(int64(1)), OK: ptr(false), Error: &struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}{"not_found", "no finished upload a"}},
		}, "not_found", ""},
		{"no id", []message{reply(1, true, `{}`)}, "no id", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := tt.in
			var sent []string
			send := func(method string, params any) error {
				b, _ := json.Marshal(params)
				sent = append(sent, method+" "+string(b))
				return nil
			}
			next := func() (message, error) {
				if len(in) == 0 {
					return message{}, fmt.Errorf("connection closed")
				}
				m := in[0]
				in = in[1:]
				return m, nil
			}
			var out, progress bytes.Buffer
			o := installOptions{splits: "all", grant: true, replace: true, target: "system"}
			err := installUploads(send, next, o, []string{"a", "b"}, &out, &progress)
			if want := `packages.install {"downgrade":false,"grant":true,"replace":true,"splits":"all","target":"system","uploads":["a","b"]}`; len(sent) != 1 || sent[0] != want {
				t.Fatalf("sent %v", sent)
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || !strings.Contains(out.String(), tt.wantOut) {
				t.Fatalf("err %v, out %q", err, out.String())
			}
			if !strings.Contains(progress.String(), "writing 5/10") || strings.Contains(progress.String(), "early") {
				t.Fatalf("progress %q", progress.String())
			}
		})
	}
}

func TestRunInstall(t *testing.T) {
	paddr, got := fakePackages(t, `{"ok":true}`, false)
	path := writeFile(t, "app.apk", zipOf(t, "AndroidManifest.xml"))
	addr := fakeDevice(t, hello, "<read>",
		`{"id":1,"ok":true,"result":{"id":"devicectl-0-app.apk","queued":0}}`,
		`{"event":"packages.installed","data":{"id":"devicectl-0-app.apk","package":"com.example.app"}}`)
	if err := run(addr, 2*time.Second, []string{"install", "-packages", paddr, path}); err != nil {
		t.Fatal(err)
	}
	if u := <-got; u.header["id"] != "devicectl-0-app.apk" {
		t.Fatalf("header %v", u.header)
	}
}

func TestRunInstallArgs(t *testing.T) {
	bundle := writeFile(t, "a.xapk", zipOf(t, "manifest.json", "a.apk"))
	apk := writeFile(t, "b.apk", zipOf(t, "AndroidManifest.xml"))
	junk := writeFile(t, "c.apk", []byte("not a zip"))
	tests := []struct {
		args    []string
		wantErr string
	}{
		{[]string{"install"}, "needs an APK"},
		{[]string{"install", "-splits", "some", apk}, "-splits"},
		{[]string{"install", "-target", "vendor", apk}, "-target"},
		{[]string{"install", bundle, apk}, "all be APKs"},
		{[]string{"install", junk}, "not a ZIP"},
		{[]string{"install", filepath.Join(t.TempDir(), "missing.apk")}, "no such file"},
		{[]string{"uninstall"}, "one package"},
	}
	for _, tt := range tests {
		addr := fakeDevice(t, hello)
		err := run(addr, time.Second, tt.args)
		if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Errorf("%v: err = %v, want %q", tt.args, err, tt.wantErr)
		}
	}
}

func TestRunUninstall(t *testing.T) {
	addr := fakeDevice(t, hello, "<read>", `{"id":1,"ok":true,"result":{"package":"com.example.app","keptData":true}}`)
	if err := run(addr, 2*time.Second, []string{"uninstall", "-keep-data", "com.example.app"}); err != nil {
		t.Fatal(err)
	}
	addr = fakeDevice(t, hello, "<read>", `{"id":1,"ok":false,"error":{"code":"not_found","message":"not installed"}}`)
	if err := run(addr, 2*time.Second, []string{"uninstall", "com.example.app"}); err == nil || !strings.Contains(err.Error(), "not_found") {
		t.Fatalf("err = %v", err)
	}
}

func FuzzSniff(f *testing.F) {
	f.Add(zipOf(f, "AndroidManifest.xml"))
	f.Add(zipOf(f, "manifest.json", "a.apk"))
	f.Add(zipOf(f, "toc.pb", "splits/base-master.apk"))
	f.Add([]byte("PK\x05\x06"))
	f.Fuzz(func(t *testing.T, b []byte) {
		kind, err := sniff(bytes.NewReader(b), int64(len(b)))
		if err == nil && kind != "apk" && kind != "xapk" && kind != "apkm" && kind != "apks" {
			t.Fatalf("kind %q", kind)
		}
	})
}

func FuzzDecodeUploadReply(f *testing.F) {
	f.Add([]byte(`{"ok":true,"id":"a","size":3,"sha256":"00"}`))
	f.Add([]byte(`{"ok":false,"error":{"code":"busy","message":"x"}}`))
	f.Add([]byte(`{"ok":"yes"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := decodeUploadReply(b)
		if err == nil && !r.OK {
			t.Fatalf("accepted a refusal %q", b)
		}
	})
}

func ptr[T any](v T) *T { return &v }
