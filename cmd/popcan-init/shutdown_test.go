package main

import (
	"testing"

	"golang.org/x/net/bpf"
)

func TestHostFilter(t *testing.T) {
	const swapoff, ioctl = 225, 29
	cases := []struct {
		name  string
		data  []byte
		plain int
		f2fs  int
	}{
		{"swapoff", seccompData(testArch, swapoff, 1), seccompRetPerm, seccompRetPerm},
		{"filesystem shutdown", seccompData(testArch, ioctl, 3, goingDown), seccompRetAllow, seccompRetPerm},
		{"binder ioctl", seccompData(testArch, ioctl, 3, 0xc0306201), seccompRetAllow, seccompRetAllow},
		{"other syscall", seccompData(testArch, 63, 3, goingDown), seccompRetAllow, seccompRetAllow},
		{"other arch swapoff", seccompData(0xc000003e, swapoff, 1), seccompRetAllow, seccompRetAllow},
		{"other arch ioctl", seccompData(0xc000003e, ioctl, 3, goingDown), seccompRetAllow, seccompRetAllow},
	}
	for _, f := range []struct {
		name  string
		ioctl uint32
	}{{"plain", 0}, {"f2fs", ioctl}} {
		vm, err := bpf.NewVM(hostFilter(testArch, swapoff, f.ioctl))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			want := c.plain
			if f.ioctl != 0 {
				want = c.f2fs
			}
			got, err := vm.Run(c.data)
			if err != nil || got != want {
				t.Errorf("%s, %s: got %#x, %v; want %#x", f.name, c.name, got, err, want)
			}
		}
	}
}
