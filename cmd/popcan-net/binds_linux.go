//go:build linux

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	bpfFuncCurrentUID = 15
	bpfSockSrcPort    = 44
)

var (
	cgroupPath    = "/sys/fs/cgroup"
	reservedPorts = "/proc/sys/net/ipv4/ip_local_reserved_ports"
	mptcpEnabled  = "/proc/sys/net/mptcp/enabled"
)

func bindProgram(portMap int) []insn {
	var a asm
	a.add(movReg(6, 1), bpfHelper(bpfFuncCurrentUID), movReg32(7, 0), modImm(7, perUserRange))
	a.jump(jltImm(7, firstAppUID, 0), "allow")
	a.jump(jleImm(7, lastAppUID, 0), "check")
	a.jump(jltImm(7, firstIsolatedUID, 0), "allow")
	a.label("check")
	a.add(ldxW(1, 6, bpfSockSrcPort), stxW(10, 1, -4))
	a.add(ldMap(1, portMap)...)
	a.add(movReg(2, 10), addImm(2, -4), bpfHelper(bpfFuncMapLookup))
	a.jump(jeqImm(0, 0, 0), "allow")
	a.add(movImm(0, 0), bpfExit())
	a.label("allow")
	a.add(movImm(0, 1), bpfExit())
	return a.done()
}

func (linuxGuard) refuseBinds(ports []int) error {
	entries := make(map[uint32]byte, len(ports))
	for _, p := range ports {
		entries[uint32(p)] = 1
	}
	m, err := numMap(entries)
	if err != nil {
		return err
	}
	defer unix.Close(m)
	cg, err := unix.Open(cgroupPath, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("%s: %w", cgroupPath, err)
	}
	defer unix.Close(cg)
	for _, at := range []uint32{unix.BPF_CGROUP_INET4_POST_BIND, unix.BPF_CGROUP_INET6_POST_BIND} {
		prog, err := loadProgram(bindProgram(m), unix.BPF_PROG_TYPE_CGROUP_SOCK, at)
		if err != nil {
			return err
		}
		attr := make([]byte, 128)
		binary.NativeEndian.PutUint32(attr[0:], uint32(cg))
		binary.NativeEndian.PutUint32(attr[4:], uint32(prog))
		binary.NativeEndian.PutUint32(attr[8:], at)
		_, err = bpfCall(unix.BPF_PROG_ATTACH, attr)
		unix.Close(prog)
		if err != nil {
			return fmt.Errorf("attach to %s: %w", cgroupPath, err)
		}
	}
	return nil
}

// Linux refuses SOCK_DESTROY on MPTCP listeners, and Android's kernels have no MPTCP.
func noMPTCP() error {
	b, err := os.ReadFile(mptcpEnabled)
	if errors.Is(err, fs.ErrNotExist) || err == nil && strings.TrimSpace(string(b)) == "0" {
		return nil
	}
	return os.WriteFile(mptcpEnabled, []byte("0"), 0)
}

func reservePorts(ports []int) error {
	b, err := os.ReadFile(reservedPorts)
	if err != nil {
		return err
	}
	have := strings.TrimSpace(string(b))
	var add []string
	for _, p := range ports {
		if !portListed(have, p) {
			add = append(add, strconv.Itoa(p))
		}
	}
	if len(add) == 0 {
		return nil
	}
	if have != "" {
		add = slices.Insert(add, 0, have)
	}
	return os.WriteFile(reservedPorts, []byte(strings.Join(add, ",")), 0)
}
