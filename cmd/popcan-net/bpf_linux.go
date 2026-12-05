//go:build linux

package main

import (
	"encoding/binary"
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
func bpfExit() insn                 { return ins(0x95, 0, 0, 0, 0) }
func jeqImm(dst byte, v int32, off int16) insn {
	return ins(0x15, dst, 0, off, v)
}
func ja(off int16) insn { return ins(0x05, 0, 0, off, 0) }
func stxDW(dst, src byte, off int16) insn {
	return ins(0x7b, dst, src, off, 0)
}
func stxW(dst, src byte, off int16) insn { return ins(0x63, dst, src, off, 0) }
func ldxW(dst, src byte, off int16) insn { return ins(0x61, dst, src, off, 0) }
func ldMap(dst byte, fd int) []insn {
	return []insn{ins(0x18, dst, bpfPseudoMapFD, 0, int32(fd)), {}}
}

func dnsProgram(uidMap, tagMap int) []insn {
	p := []insn{movReg(6, 1)}
	if tagMap >= 0 {
		p = append(p, bpfHelper(bpfFuncSocketCookie), stxDW(10, 0, -8))
		p = append(p, ldMap(1, tagMap)...)
		p = append(p, movReg(2, 10), addImm(2, -8), bpfHelper(bpfFuncMapLookup),
			jeqImm(0, 0, 2), ldxW(0, 0, 0), ja(2))
	}
	p = append(p, movReg(1, 6), bpfHelper(bpfFuncSocketUID), stxW(10, 0, -12))
	p = append(p, ldMap(1, uidMap)...)
	return append(p, movReg(2, 10), addImm(2, -12), bpfHelper(bpfFuncMapLookup),
		jeqImm(0, 0, 2), movImm(0, 1), bpfExit(), movImm(0, 0), bpfExit())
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

func uidMap(uids []uint32) (int, error) {
	attr := make([]byte, 128)
	binary.NativeEndian.PutUint32(attr[0:], unix.BPF_MAP_TYPE_HASH)
	binary.NativeEndian.PutUint32(attr[4:], 4)
	binary.NativeEndian.PutUint32(attr[8:], 1)
	binary.NativeEndian.PutUint32(attr[12:], uint32(max(len(uids), 1)))
	fd, err := bpfCall(unix.BPF_MAP_CREATE, attr)
	if err != nil {
		return -1, fmt.Errorf("bpf map: %w", err)
	}
	one := byte(1)
	for _, u := range uids {
		key := u
		attr := make([]byte, 128)
		binary.NativeEndian.PutUint32(attr[0:], uint32(fd))
		binary.NativeEndian.PutUint64(attr[8:], ptr(&key))
		binary.NativeEndian.PutUint64(attr[16:], ptr(&one))
		_, err := bpfCall(unix.BPF_MAP_UPDATE_ELEM, attr)
		runtime.KeepAlive(&key)
		runtime.KeepAlive(&one)
		if err != nil {
			unix.Close(fd)
			return -1, fmt.Errorf("bpf map update: %w", err)
		}
	}
	return fd, nil
}

func loadSocketFilter(p []insn) (int, error) {
	code := make([]byte, 8*len(p))
	for i, in := range p {
		code[8*i] = in.code
		code[8*i+1] = in.regs
		binary.NativeEndian.PutUint16(code[8*i+2:], uint16(in.off))
		binary.NativeEndian.PutUint32(code[8*i+4:], uint32(in.imm))
	}
	license := []byte("Apache-2.0\x00")
	log := make([]byte, 4096)
	attr := make([]byte, 128)
	binary.NativeEndian.PutUint32(attr[0:], unix.BPF_PROG_TYPE_SOCKET_FILTER)
	binary.NativeEndian.PutUint32(attr[4:], uint32(len(p)))
	binary.NativeEndian.PutUint64(attr[8:], ptr(&code[0]))
	binary.NativeEndian.PutUint64(attr[16:], ptr(&license[0]))
	binary.NativeEndian.PutUint32(attr[24:], 1)
	binary.NativeEndian.PutUint32(attr[28:], uint32(len(log)))
	binary.NativeEndian.PutUint64(attr[32:], ptr(&log[0]))
	fd, err := bpfCall(unix.BPF_PROG_LOAD, attr)
	runtime.KeepAlive(code)
	runtime.KeepAlive(license)
	runtime.KeepAlive(log)
	if err != nil {
		return -1, fmt.Errorf("bpf prog: %w: %s", err, unix.ByteSliceToString(log))
	}
	return fd, nil
}

func loadDNSProgram(uids []uint32) (int, error) {
	m, err := uidMap(uids)
	if err != nil {
		return -1, err
	}
	defer unix.Close(m)
	tags, err := bpfObjGet(cookieTagMap, bpfFRdonly)
	if err == nil {
		defer unix.Close(tags)
	}
	return loadSocketFilter(dnsProgram(m, tags))
}

func xtBPFInfo(fd int) []byte {
	b := make([]byte, xtBPFInfoSize)
	binary.NativeEndian.PutUint16(b[0:], xtBPFModeFD)
	binary.NativeEndian.PutUint32(b[4:], uint32(fd))
	return b
}
