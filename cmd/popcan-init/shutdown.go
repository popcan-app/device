package main

import "golang.org/x/net/bpf"

const (
	seccompRetPerm = 0x00050001
	// goingDown is F2FS_IOC_SHUTDOWN, the same number on every filesystem that has one.
	goingDown = 0x8004587d
)

// hostFilter refuses what Android's init does to a phone's own kernel while it
// shuts down and what would reach the node here: swapoff of /dev/block/zram0
// and, when ioctl isn't 0, shutting down the filesystem /data is on.
func hostFilter(arch, swapoff, ioctl uint32) []bpf.Instruction {
	if ioctl == 0 {
		return []bpf.Instruction{
			bpf.LoadAbsolute{Off: 4, Size: 4},
			bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: arch, SkipTrue: 2},
			bpf.LoadAbsolute{Off: 0, Size: 4},
			bpf.JumpIf{Cond: bpf.JumpEqual, Val: swapoff, SkipTrue: 1},
			bpf.RetConstant{Val: seccompRetAllow},
			bpf.RetConstant{Val: seccompRetPerm},
		}
	}
	return []bpf.Instruction{
		bpf.LoadAbsolute{Off: 4, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: arch, SkipTrue: 5},
		bpf.LoadAbsolute{Off: 0, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: swapoff, SkipTrue: 4},
		bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: ioctl, SkipTrue: 2},
		bpf.LoadAbsolute{Off: 24, Size: 4},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: goingDown, SkipTrue: 1},
		bpf.RetConstant{Val: seccompRetAllow},
		bpf.RetConstant{Val: seccompRetPerm},
	}
}
