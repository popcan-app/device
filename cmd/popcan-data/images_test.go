package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = color.Gray{Y: byte(i)}.Y
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestFindImages(t *testing.T) {
	l := testLayout(t)
	pkg := "com.example.app"
	root := l.root("data", pkg)
	write(t, root+"/cache/image_manager_disk_cache/a.0", string(pngBytes(t, 300, 200)))
	webview := append(append([]byte("\x30\x5c\x72\xa8\x1b\x6d\xfb\xfc"+strings.Repeat("k", 120)), jpegBytes(t, 640, 480)...), []byte("trailer")...)
	write(t, root+"/app_webview/Default/HTTP Cache/Cache_Data/f00_0", string(webview))
	write(t, root+"/files/notes.txt", strings.Repeat("plain text ", 20))
	write(t, root+"/shared_prefs/elsewhere.png", string(pngBytes(t, 10, 10)))
	write(t, root+"/cache/tiny", "x")
	if err := os.Symlink(root+"/cache/image_manager_disk_cache/a.0", root+"/cache/link.png"); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(root+"/cache/image_manager_disk_cache/a.0", old, old); err != nil {
		t.Fatal(err)
	}

	list, err := findImages(l, pkg, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Images) != 2 || list.Truncated {
		t.Fatalf("images %+v", list)
	}
	web, glide := list.Images[0], list.Images[1]
	if web.Path != "data/app_webview/Default/HTTP Cache/Cache_Data/f00_0" || web.Format != "jpeg" || web.Width != 640 || web.Height != 480 || web.Offset != 128 || !web.Probed {
		t.Fatalf("webview entry %+v", web)
	}
	if glide.Path != "data/cache/image_manager_disk_cache/a.0" || glide.Format != "png" || glide.Width != 300 || glide.Offset != 0 {
		t.Fatalf("glide entry %+v", glide)
	}

	list, err = findImages(l, pkg, old.Add(time.Minute).UnixMilli(), 0)
	if err != nil {
		t.Fatal(err)
	}
	var unprobed int
	for _, e := range list.Images {
		if !e.Probed {
			unprobed++
			if e.Format != "" || e.Width != 0 {
				t.Fatalf("an old file was read: %+v", e)
			}
		}
	}
	if unprobed != 1 {
		t.Fatalf("since did not skip the old file: %+v", list.Images)
	}

	list, err = findImages(l, pkg, 0, 1)
	if err != nil || len(list.Images) != 1 || !list.Truncated || list.Images[0].Path != web.Path {
		t.Fatalf("max: %+v %v", list, err)
	}
}

func TestReadImage(t *testing.T) {
	l := testLayout(t)
	pkg := "com.example.app"
	root := l.root("data", pkg)
	img := jpegBytes(t, 64, 64)
	write(t, root+"/cache/http/a.1", "HEADER--"+string(img))
	write(t, root+"/cache/secret.txt", strings.Repeat("token=abc ", 20))
	write(t, root+"/databases/x.png", string(img))
	write(t, root+"/cache/big.png", string(append(pngBytes(t, 2, 2), make([]byte, maxImageRead)...)))
	if err := os.Symlink(root+"/databases", root+"/cache/db"); err != nil {
		t.Fatal(err)
	}

	got, f := readImage(l, pkg, "data/cache/http/a.1", 8)
	if f != nil || !bytes.Equal(got.Data, img) || got.Size != int64(len(img)) {
		t.Fatalf("read %d bytes, %v", len(got.Data), f)
	}
	for _, c := range []struct {
		path   string
		offset int64
		code   string
	}{
		{"data/cache/http/a.1", 0, "rejected"},
		{"data/cache/secret.txt", 0, "rejected"},
		{"data/databases/x.png", 0, "bad_params"},
		{"data/cache/../databases/x.png", 0, "bad_params"},
		{"user_de/cache/a", 0, "bad_params"},
		{"/data/cache/http/a.1", 0, "bad_params"},
		{"data/cache/db/x.png", 0, "not_found"},
		{"data/cache/big.png", 0, "rejected"},
		{"data/cache/http/a.1", imageProbe + 1, "bad_params"},
		{"data/cache/missing", 0, "not_found"},
	} {
		if _, f := readImage(l, pkg, c.path, c.offset); f == nil || f.Code != c.code {
			t.Errorf("%s@%d: %v, want %s", c.path, c.offset, f, c.code)
		}
	}
}

func TestProbeWebP(t *testing.T) {
	lossy := []byte("RIFF\x00\x00\x00\x00WEBPVP8 \x00\x00\x00\x00\x00\x00\x00\x9d\x01\x2a\x40\x01\xf0\x00")
	lossless := []byte("RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00\x2f\x3f\xc0\x0e\x00\x00")
	extended := []byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x1f\x03\x00\xdf\x01\x00")
	for _, c := range []struct {
		b    []byte
		w, h int
	}{{lossy, 320, 240}, {lossless, 64, 60}, {extended, 800, 480}} {
		w, h, ok := webpSize(bytes.NewReader(c.b))
		if !ok || w != c.w || h != c.h {
			t.Errorf("%q: %dx%d %v, want %dx%d", c.b[12:16], w, h, ok, c.w, c.h)
		}
	}
}

func FuzzProbeImage(f *testing.F) {
	f.Add([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x01\x00\x00\x00\x01\x00\x08\x06\x00\x00\x00"))
	f.Add([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\x1f\x03\x00\xdf\x01\x00"))
	f.Add([]byte("junk\xff\xd8\xff\xe0\x00\x10JFIF"))
	f.Fuzz(func(t *testing.T, b []byte) {
		p := t.TempDir() + "/f"
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		fh, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer fh.Close()
		if e, ok := probeImage(fh, int64(len(b))); ok && (e.Width <= 0 || e.Height <= 0 || e.Offset < 0 || e.Offset >= int64(len(b))) {
			t.Fatalf("probe %+v", e)
		}
	})
}
