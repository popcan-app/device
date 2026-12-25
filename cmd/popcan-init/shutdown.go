package main

import "golang.org/x/net/bpf"

const (
	seccompRetPerm = 0x00050001
	// goingDown is F2FS_IOC_SHUTDOWN, the same number on every filesystem that has one.
	goingDown       = 0x8004587d
	binderFreeze    = 0x400c620e
	binderFreezeGet = 0xc00c620f
)

type syscalls struct {
	arch, swapoff uint32
	ioctl         []uint32
	// compat is the 32-bit architecture the same kernel also runs.
	compat, compatIoctl uint32
}

var hostSyscalls = map[string]syscalls{
	"amd64": {arch: 0xc000003e, swapoff: 168, ioctl: []uint32{16, x32 | 514}, compat: 0x40000003, compatIoctl: 54},
	"arm64": {arch: 0xc00000b7, swapoff: 225, ioctl: []uint32{29}, compat: 0x40000028, compatIoctl: 54},
}

const x32 = 0x40000000

// hostFilter refuses the swapoff of /dev/block/zram0 in the shutdown of
// Android's init, the binder driver's freezer (DECISIONS 147) and, on f2fs,
// shutting down the filesystem /data is on. Arguments are read only for ioctl,
// so the kernel still answers every other call from its cache of allowed ones.
func hostFilter(s syscalls, f2fs bool) []bpf.Instruction {
	commands := []uint32{binderFreeze, binderFreezeGet}
	if f2fs {
		commands = append(commands, goingDown)
	}
	calls, cmds := uint8(len(s.ioctl)), uint8(len(commands))
	prog := []bpf.Instruction{
		bpf.LoadAbsolute{Off: 4, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: s.compat, SkipTrue: 4 + calls},
		bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: s.arch, SkipTrue: 2 + calls},
		bpf.LoadAbsolute{Off: 0, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: s.swapoff, SkipTrue: 5 + calls + cmds},
	}
	for i, nr := range s.ioctl {
		prog = append(prog, bpf.JumpIf{Cond: bpf.JumpEqual, Val: nr, SkipTrue: 2 + calls - uint8(i)})
	}
	prog = append(prog,
		bpf.RetConstant{Val: seccompRetAllow},
		bpf.LoadAbsolute{Off: 0, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: s.compatIoctl, SkipTrue: 1 + cmds},
		bpf.LoadAbsolute{Off: 24, Size: 4},
	)
	for i, cmd := range commands {
		prog = append(prog, bpf.JumpIf{Cond: bpf.JumpEqual, Val: cmd, SkipTrue: cmds - uint8(i)})
	}
	return append(prog, bpf.RetConstant{Val: seccompRetAllow}, bpf.RetConstant{Val: seccompRetPerm})
}
