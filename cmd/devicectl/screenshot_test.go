package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestParseScreenshot(t *testing.T) {
	tests := []struct {
		args    []string
		want    string
		wantErr bool
	}{
		{args: []string{"a.png"}, want: `{"format":"png","id":0}`},
		{args: []string{"-display", "3", "-format", "jpeg", "-quality", "60", "-max-side", "720", "a.jpg"}, want: `{"format":"jpeg","id":3,"maxSide":720,"quality":60}`},
		{args: []string{"-format", "webp", "a"}, wantErr: true},
		{args: []string{}, wantErr: true},
	}
	for _, tt := range tests {
		o, err := parseScreenshot(tt.args)
		if tt.wantErr != (err != nil) {
			t.Fatalf("%v: err %v", tt.args, err)
		}
		if err != nil {
			continue
		}
		got, _ := json.Marshal(o.params)
		if string(got) != tt.want {
			t.Errorf("%v: params %s, want %s", tt.args, got, tt.want)
		}
	}
}

func TestSaveScreenshot(t *testing.T) {
	out := filepath.Join(t.TempDir(), "s.jpg")
	img := []byte{0xff, 0xd8, 0xff, 0xd9}
	res, _ := json.Marshal(map[string]any{"id": 0, "width": 2, "height": 1, "format": "jpeg", "jpeg": base64.StdEncoding.EncodeToString(img)})
	var log bytes.Buffer
	if err := saveScreenshot(res, "jpeg", out, &log); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); !bytes.Equal(b, img) {
		t.Fatalf("wrote %x", b)
	}
	if err := saveScreenshot(res, "png", out, &log); err == nil {
		t.Fatal("a reply without png was accepted")
	}
}
