//go:build linux

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"

	"golang.org/x/sys/unix"
)

const (
	bpfFuncMapLookup    = 1
	bpfFuncSocketCookie = 46
	bpfFuncSocketUID    = 47
	bpfPseudoMapFD      = 1
	bpfFRdonly          = 1 << 3
	xtBPFModeFD         = 2
	xtBPFInfoSize       = 528
)

var cookieTagMap = "/sys/fs/bpf/netd_shared/map_netd_cookie_tag_map"

type insn struct {
	code byte
	regs byte
	off  int16
	imm  int32
}

func ins(code byte, dst, src byte, off int16, imm int32) insn {
	return insn{code: code, regs: src<<4 | dst, off: off, imm: imm}
}

func movReg(dst, src byte) insn     { return ins(0xbf, dst, src, 0, 0) }
func movImm(dst byte, v int32) insn { return ins(0xb7, dst, 0, 0, v) }
func addImm(dst byte, v int32) insn { return ins(0x07, dst, 0, 0, v) }
func bpfHelper(fn int32) insn       { return ins(0x85, 0, 0, 0, fn) }
func jaInsn() insn                  { return ins(0x05, 0, 0, 0, 0) }
func bpfExit() insn                 { return ins(0x95, 0, 0, 0, 0) }
func jeqImm(dst byte, v int32, off int16) insn {
	return ins(0x15, dst, 0, off, v)
}
func jneImm(dst byte, v int32, off int16) insn {
	return ins(0x55, dst, 0, off, v)
}
func jgeImm(dst byte, v int32, off int16) insn {
	return ins(0x35, dst, 0, off, v)
}
func jleImm(dst byte, v int32, off int16) insn {
	return ins(0xb5, dst, 0, off, v)
}
func jltImm(dst byte, v int32, off int16) insn {
	return ins(0xa5, dst, 0, off, v)
}
func modImm(dst byte, v int32) insn      { return ins(0x97, dst, 0, 0, v) }
func movReg32(dst, src byte) insn        { return ins(0xbc, dst, src, 0, 0) }
func ldxB(dst, src byte, off int16) insn { return ins(0x71, dst, src, off, 0) }
func stxDW(dst, src byte, off int16) insn {
	return ins(0x7b, dst, src, off, 0)
}
func stxW(dst, src byte, off int16) insn { return ins(0x63, dst, src, off, 0) }
func ldxW(dst, src byte, off int16) insn { return ins(0x61, dst, src, off, 0) }
func ldMap(dst byte, fd int) []insn {
	return []insn{ins(0x18, dst, bpfPseudoMapFD, 0, int32(fd)), {}}
}

type asm struct {
	p      []insn
	jumps  map[int]string
	labels map[string]int
}

func (a *asm) add(in ...insn) { a.p = append(a.p, in...) }

func (a *asm) jump(in insn, label string) {
	if a.jumps == nil {
		a.jumps = map[int]string{}
	}
	a.jumps[len(a.p)] = label
	a.p = append(a.p, in)
}

func (a *asm) label(name string) {
	if a.labels == nil {
		a.labels = map[string]int{}
	}
	a.labels[name] = len(a.p)
}

func (a *asm) done() []insn {
	for i, l := range a.jumps {
		a.p[i].off = int16(a.labels[l] - i - 1)
	}
	return a.p
}

func lookupUID(a *asm, uidMap int) {
	a.add(ldMap(1, uidMap)...)
	a.add(movReg(2, 10), addImm(2, -4), bpfHelper(bpfFuncMapLookup))
	a.jump(jneImm(0, 0, 0), "found")
}

func uidProgram(uidMap, tagMap int, p Prog) []insn {
	var a asm
	a.add(movReg(6, 1), bpfHelper(bpfFuncSocketUID), movReg(7, 0), stxW(10, 0, -4))
	lookupUID(&a, uidMap)
	if tagMap >= 0 {
		a.jump(jgeImm(7, firstAppUID, 0), "app")
		a.add(movReg(1, 6), bpfHelper(bpfFuncSocketCookie), stxDW(10, 0, -16))
		a.add(ldMap(1, tagMap)...)
		a.add(movReg(2, 10), addImm(2, -16), bpfHelper(bpfFuncMapLookup))
		a.jump(jeqImm(0, 0, 0), "miss")
		a.add(ldxW(0, 0, 0), stxW(10, 0, -4))
		lookupUID(&a, uidMap)
		a.jump(jaInsn(), "miss")
	}
	a.label("app")
	a.jump(jltImm(7, firstAppUID, 0), "miss")
	if p.Rest {
		a.jump(jleImm(7, lastAppUID, 0), "match")
	}
	if p.Isolated {
		a.jump(jltImm(7, firstIsolatedUID, 0), "miss")
		a.jump(jleImm(7, lastIsolatedUID, 0), "match")
	}
	if p.Others || p.Unlisted {
		strangers := "miss"
		if p.Others {
			strangers = "match"
		}
		a.jump(jgeImm(7, guardedUsers*perUserRange, 0), strangers)
		a.jump(jltImm(7, perUserRange, 0), "miss")
		a.add(movReg32(8, 7), modImm(8, perUserRange))
		if p.Unlisted {
			a.jump(jltImm(8, firstAppUID, 0), "miss")
			a.jump(jleImm(8, lastAppUID, 0), "match")
		}
		if p.Others {
			a.jump(jltImm(8, firstIsolatedUID, 0), "miss")
			a.jump(jleImm(8, lastIsolatedUID, 0), "match")
		}
	}
	a.label("miss")
	a.add(movImm(0, 0), bpfExit())
	a.label("found")
	a.add(ldxB(0, 0, 0))
	a.jump(jeqImm(0, 0, 0), "miss")
	a.label("match")
	a.add(movImm(0, 1), bpfExit())
	return a.done()
}

func bpfObjGet(path string, flags uint32) (int, error) {
	name, err := unix.BytePtrFromString(path)
	if err != nil {
		return -1, err
	}
	attr := make([]byte, 128)
	binary.NativeEndian.PutUint64(attr[0:], ptr(name))
	binary.NativeEndian.PutUint32(attr[12:], flags)
	fd, err := bpfCall(unix.BPF_OBJ_GET, attr)
	runtime.KeepAlive(name)
	return fd, err
}

func bpfObjPin(fd int, path string) error {
	name, err := unix.BytePtrFromString(path)
	if err != nil {
		return err
	}
	attr := make([]byte, 128)
	binary.NativeEndian.PutUint64(attr[0:], ptr(name))
	binary.NativeEndian.PutUint32(attr[8:], uint32(fd))
	_, err = bpfCall(unix.BPF_OBJ_PIN, attr)
	runtime.KeepAlive(name)
	return err
}

func numMap(entries map[uint32]byte) (int, error) {
	attr := make([]byte, 128)
	binary.NativeEndian.PutUint32(attr[0:], unix.BPF_MAP_TYPE_HASH)
	binary.NativeEndian.PutUint32(attr[4:], 4)
	binary.NativeEndian.PutUint32(attr[8:], 1)
	binary.NativeEndian.PutUint32(attr[12:], uint32(max(len(entries), 1)))
	fd, err := bpfCall(unix.BPF_MAP_CREATE, attr)
	if err != nil {
		return -1, fmt.Errorf("bpf map: %w", err)
	}
	for key, val := range entries {
		attr := make([]byte, 128)
		binary.NativeEndian.PutUint32(attr[0:], uint32(fd))
		binary.NativeEndian.PutUint64(attr[8:], ptr(&key))
		binary.NativeEndian.PutUint64(attr[16:], ptr(&val))
		_, err := bpfCall(unix.BPF_MAP_UPDATE_ELEM, attr)
		runtime.KeepAlive(&key)
		runtime.KeepAlive(&val)
		if err != nil {
			unix.Close(fd)
			return -1, fmt.Errorf("bpf map update: %w", err)
		}
	}
	return fd, nil
}

// untilTaken repeats a program load the verifier gave up on because a signal,
// such as the Go runtime's own preemption, was pending.
func untilTaken(load func() (int, error)) (fd int, err error) {
	for range 10 {
		if fd, err = load(); !errors.Is(err, unix.EAGAIN) {
			break
		}
	}
	return fd, err
}

func loadProgram(p []insn, kind, attach uint32) (int, error) {
	code := make([]byte, 8*len(p))
	for i, in := range p {
		code[8*i] = in.code
		code[8*i+1] = in.regs
		binary.NativeEndian.PutUint16(code[8*i+2:], uint16(in.off))
		binary.NativeEndian.PutUint32(code[8*i+4:], uint32(in.imm))
	}
	license := []byte("LicenseRef-PolyForm-Shield-1.0.0\x00")
	log := make([]byte, 4096)
	attr := make([]byte, 128)
	binary.NativeEndian.PutUint32(attr[0:], kind)
	binary.NativeEndian.PutUint32(attr[4:], uint32(len(p)))
	binary.NativeEndian.PutUint64(attr[8:], ptr(&code[0]))
	binary.NativeEndian.PutUint64(attr[16:], ptr(&license[0]))
	binary.NativeEndian.PutUint32(attr[24:], 1)
	binary.NativeEndian.PutUint32(attr[28:], uint32(len(log)))
	binary.NativeEndian.PutUint64(attr[32:], ptr(&log[0]))
	binary.NativeEndian.PutUint32(attr[68:], attach)
	fd, err := untilTaken(func() (int, error) { return bpfCall(unix.BPF_PROG_LOAD, attr) })
	runtime.KeepAlive(code)
	runtime.KeepAlive(license)
	runtime.KeepAlive(log)
	if err != nil {
		return -1, fmt.Errorf("bpf prog: %w: %s", err, unix.ByteSliceToString(log))
	}
	return fd, nil
}

func loadUIDProgram(p Prog) (int, error) {
	entries := make(map[uint32]byte, len(p.UIDs)+len(p.Except))
	for _, u := range p.Except {
		entries[u] = 0
	}
	for _, u := range p.UIDs {
		entries[u] = 1
	}
	m, err := numMap(entries)
	if err != nil {
		return -1, err
	}
	defer unix.Close(m)
	tags := -1
	if p.Tagged {
		if t, err := bpfObjGet(cookieTagMap, bpfFRdonly); err == nil {
			tags = t
			defer unix.Close(tags)
		}
	}
	return loadProgram(uidProgram(m, tags, p), unix.BPF_PROG_TYPE_SOCKET_FILTER, 0)
}

func xtBPFInfo(fd int) []byte {
	b := make([]byte, xtBPFInfoSize)
	binary.NativeEndian.PutUint16(b[0:], xtBPFModeFD)
	binary.NativeEndian.PutUint32(b[4:], uint32(fd))
	return b
}
