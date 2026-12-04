//go:build linux

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestZygoteSockets(t *testing.T) {
	table := `Num       RefCount Protocol Flags    Type St Inode Path
0000000000000000: 00000002 00000000 00010000 0001 01 5653607 /dev/socket/pcinstr/control
0000000000000000: 00000002 00000000 00010000 0001 01 5653124 @/pcinstr-zygote-cf4d14eb580f44249c7d9cbcf95bdc6d
0000000000000000: 00000003 00000000 00000000 0001 03 5653125 @/pcinstr-zygote-cf4d14eb580f44249c7d9cbcf95bdc6d
0000000000000000: 00000002 00000000 00010000 0001 01 5652238 @9f2c0e5b1d6a4c3e8f7a6b5c4d3e2f1a
0000000000000000: 00000002 00000000 00010000 0001 01 5652239 @/frida-zymbiote-f9af4bef60724543808352d445d869b1
`
	f := filepath.Join(t.TempDir(), "unix")
	if err := os.WriteFile(f, []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	zygotePrefix = "/pcinstr-zygote-"
	got := zygoteSockets(f)
	want := []string{"/pcinstr-zygote-cf4d14eb580f44249c7d9cbcf95bdc6d", "/pcinstr-zygote-cf4d14eb580f44249c7d9cbcf95bdc6d"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if zygoteSockets(filepath.Join(t.TempDir(), "missing")) != nil {
		t.Fatal("missing table")
	}
}
