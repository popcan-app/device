package main

import (
	"fmt"
	"testing"

	"golang.org/x/net/bpf"
)

func TestHostFilter(t *testing.T) {
	const highHalf = uint64(0xffffffff) << 32
	type way struct{ arch, nr uint32 }
	callers := map[string][]way{
		"amd64": {{0xc000003e, 16}, {0xc000003e, 0x40000000 | 514}, {0x40000003, 54}},
		"arm64": {{0xc00000b7, 29}, {0x40000028, 54}},
	}
	if len(callers) != len(hostSyscalls) {
		t.Fatalf("%d architectures tested, %d filtered", len(callers), len(hostSyscalls))
	}
	type call struct {
		name  string
		data  []byte
		plain int
		f2fs  int
	}
	for goarch, s := range hostSyscalls {
		cases := []call{
			{"swapoff", seccompData(s.arch, s.swapoff, 1), seccompRetPerm, seccompRetPerm},
			{"another syscall", seccompData(s.arch, 63, 3, goingDown), seccompRetAllow, seccompRetAllow},
			{"another syscall with a binder number", seccompData(s.arch, 63, 3, binderFreeze), seccompRetAllow, seccompRetAllow},
			{"another 32-bit syscall", seccompData(s.compat, 63, 3, binderFreeze), seccompRetAllow, seccompRetAllow},
			{"ioctl's number in 32 bits, made in 64", seccompData(s.arch, s.compatIoctl, 3, binderFreeze), seccompRetAllow, seccompRetAllow},
			{"swapoff of an unknown architecture", seccompData(0x80000015, s.swapoff, 1), seccompRetAllow, seccompRetAllow},
			{"no arguments", seccompData(s.arch, s.ioctl[0], 3, 0), seccompRetAllow, seccompRetAllow},
			{"the number in the wrong argument", seccompData(s.arch, s.ioctl[0], binderFreeze, 0, binderFreeze), seccompRetAllow, seccompRetAllow},
			{"the number in the high half", seccompData(s.arch, s.ioctl[0], 3, uint64(binderFreeze)<<32), seccompRetAllow, seccompRetAllow},
		}
		for _, w := range callers[goarch] {
			for _, c := range []struct {
				name        string
				cmd         uint64
				plain, f2fs int
			}{
				{"binder freeze", 0x400c620e, seccompRetPerm, seccompRetPerm},
				{"binder freeze with a high half", highHalf | 0x400c620e, seccompRetPerm, seccompRetPerm},
				{"binder freeze state", 0xc00c620f, seccompRetPerm, seccompRetPerm},
				{"filesystem shutdown", goingDown, seccompRetAllow, seccompRetPerm},
				{"filesystem shutdown with a high half", highHalf | goingDown, seccompRetAllow, seccompRetPerm},
				{"binder call", 0xc0306201, seccompRetAllow, seccompRetAllow},
				{"binder version", 0xc0046209, seccompRetAllow, seccompRetAllow},
			} {
				cases = append(cases, call{fmt.Sprintf("%s by %#x/%#x", c.name, w.arch, w.nr), seccompData(w.arch, w.nr, 3, c.cmd), c.plain, c.f2fs})
			}
		}
		for _, f2fs := range []bool{false, true} {
			vm, err := bpf.NewVM(hostFilter(s, f2fs))
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range cases {
				want := c.plain
				if f2fs {
					want = c.f2fs
				}
				got, err := vm.Run(c.data)
				if err != nil || got != want {
					t.Errorf("%s, f2fs %t, %s: got %#x, %v; want %#x", goarch, f2fs, c.name, got, err, want)
				}
			}
		}
	}
}
