package main

import (
	"testing"

	"golang.org/x/net/bpf"
)

func TestNamespaceFilter(t *testing.T) {
	const threadFlags, newNet = 0x3d0f00, 0x40000000
	for name, abis := range namespaceSyscalls {
		prog := namespaceFilter(abis)
		if _, err := bpf.Assemble(prog); err != nil {
			t.Fatal(err)
		}
		vm, err := bpf.NewVM(prog)
		if err != nil {
			t.Fatal(err)
		}
		check := func(what string, arch, nr uint32, arg uint64, want int) {
			t.Helper()
			got, err := vm.Run(seccompData(arch, nr, arg))
			if err != nil || got != want {
				t.Errorf("%s %s, arch %#x nr %d: got %#x, %v; want %#x", name, what, arch, nr, got, err, want)
			}
		}
		for _, a := range abis {
			for _, nr := range a.flagged {
				check("user namespace", a.arch, nr, cloneNewUser|17, seccompRetPerm)
				check("user namespace with others", a.arch, nr, cloneNewUser|newNet, seccompRetPerm)
				check("thread", a.arch, nr, threadFlags, seccompRetAllow)
				check("network namespace", a.arch, nr, newNet, seccompRetAllow)
				check("other architecture", 0xc0000015, nr, cloneNewUser, seccompRetAllow)
			}
			for _, nr := range a.clone3 {
				check("clone3", a.arch, nr, 0, seccompRetNoSys)
			}
			check("other call", a.arch, 1, cloneNewUser, seccompRetAllow)
		}
	}
}
