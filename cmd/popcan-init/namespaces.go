package main

import "golang.org/x/net/bpf"

const (
	seccompRetNoSys = 0x00050026
	cloneNewUser    = 0x10000000
)

type cloneCalls struct {
	arch    uint32
	flagged []uint32
	clone3  []uint32
}

var namespaceSyscalls = map[string][]cloneCalls{
	"amd64": {
		{arch: 0xc000003e, flagged: []uint32{56, 272, x32 | 56, x32 | 272}, clone3: []uint32{435, x32 | 435}},
		{arch: 0x40000003, flagged: []uint32{120, 310}, clone3: []uint32{435}},
	},
	"arm64": {
		{arch: 0xc00000b7, flagged: []uint32{220, 97}, clone3: []uint32{435}},
		{arch: 0x40000028, flagged: []uint32{120, 337}, clone3: []uint32{435}},
	},
}

// namespaceFilter refuses new user namespaces. clone3 keeps its flags in
// memory, which a filter can't read, so it is missing and callers use clone.
func namespaceFilter(abis []cloneCalls) []bpf.Instruction {
	tail := []bpf.Instruction{
		bpf.LoadAbsolute{Off: 16, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: cloneNewUser, SkipTrue: 1},
		bpf.RetConstant{Val: seccompRetAllow},
		bpf.RetConstant{Val: seccompRetPerm},
		bpf.RetConstant{Val: seccompRetNoSys},
	}
	size := 2
	for _, a := range abis {
		size += 3 + len(a.flagged) + len(a.clone3)
	}
	prog := []bpf.Instruction{bpf.LoadAbsolute{Off: 4, Size: 4}}
	jump := func(nr uint32, to int) {
		prog = append(prog, bpf.JumpIf{Cond: bpf.JumpEqual, Val: nr, SkipTrue: uint8(size + to - len(prog) - 1)})
	}
	for _, a := range abis {
		prog = append(prog,
			bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: a.arch, SkipTrue: uint8(2 + len(a.flagged) + len(a.clone3))},
			bpf.LoadAbsolute{Off: 0, Size: 4},
		)
		for _, nr := range a.flagged {
			jump(nr, 0)
		}
		for _, nr := range a.clone3 {
			jump(nr, 4)
		}
		prog = append(prog, bpf.RetConstant{Val: seccompRetAllow})
	}
	return append(append(prog, bpf.RetConstant{Val: seccompRetAllow}), tail...)
}
