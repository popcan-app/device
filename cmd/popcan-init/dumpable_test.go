package main

import (
	"encoding/binary"
	"testing"

	"golang.org/x/net/bpf"
)

const (
	testArch  = 0xc00000b7
	testPrctl = 167
)

// seccompData lays out struct seccomp_data with each word big-endian, the
// byte order x/net/bpf's VM loads in.
func seccompData(arch, nr uint32, args ...uint64) []byte {
	b := make([]byte, 64)
	binary.BigEndian.PutUint32(b[0:], nr)
	binary.BigEndian.PutUint32(b[4:], arch)
	for i, a := range args {
		binary.BigEndian.PutUint32(b[16+8*i:], uint32(a))
		binary.BigEndian.PutUint32(b[20+8*i:], uint32(a>>32))
	}
	return b
}

func TestDumpableFilter(t *testing.T) {
	vm, err := bpf.NewVM(dumpableFilter(testArch, testPrctl))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		data []byte
		want int
	}{
		{"restore 2", seccompData(testArch, testPrctl, prSetDumpable, 2), seccompRetErrno},
		{"set 1", seccompData(testArch, testPrctl, prSetDumpable, 1), seccompRetAllow},
		{"set 0", seccompData(testArch, testPrctl, prSetDumpable, 0), seccompRetAllow},
		{"set 3", seccompData(testArch, testPrctl, prSetDumpable, 3), seccompRetAllow},
		{"get", seccompData(testArch, testPrctl, 3, 0), seccompRetAllow},
		{"other prctl with 2", seccompData(testArch, testPrctl, 15, 2), seccompRetAllow},
		{"other syscall", seccompData(testArch, 63, prSetDumpable, 2), seccompRetAllow},
		{"other arch", seccompData(0xc000003e, testPrctl, prSetDumpable, 2), seccompRetAllow},
	}
	for _, c := range cases {
		got, err := vm.Run(c.data)
		if err != nil || got != c.want {
			t.Errorf("%s: got %#x, %v; want %#x", c.name, got, err, c.want)
		}
	}
}
