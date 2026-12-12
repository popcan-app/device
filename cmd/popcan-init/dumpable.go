package main

import "golang.org/x/net/bpf"

const (
	seccompRetAllow = 0x7fff0000
	seccompRetErrno = 0x00050000
	prSetDumpable   = 4
	suidDumpRoot    = 2
)

// dumpableFilter turns prctl(PR_SET_DUMPABLE, 2), which the kernel always
// refuses, into a successful no-op (DECISIONS 76).
func dumpableFilter(arch, prctl uint32) []bpf.Instruction {
	return []bpf.Instruction{
		bpf.LoadAbsolute{Off: 4, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: arch, SkipTrue: 6},
		bpf.LoadAbsolute{Off: 0, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: prctl, SkipTrue: 4},
		bpf.LoadAbsolute{Off: 16, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: prSetDumpable, SkipTrue: 2},
		bpf.LoadAbsolute{Off: 24, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: suidDumpRoot, SkipTrue: 1},
		bpf.RetConstant{Val: seccompRetAllow},
		bpf.RetConstant{Val: seccompRetErrno},
	}
}
