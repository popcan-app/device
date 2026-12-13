package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

func freezeUID(cgroupRoot string, uid int, frozen bool) ([]int, *failure) {
	if uid < 0 {
		return nil, fail("bad_params", "invalid uid")
	}
	dirs := []string{
		filepath.Join(cgroupRoot, "apps", fmt.Sprintf("uid_%d", uid)),
		filepath.Join(cgroupRoot, fmt.Sprintf("uid_%d", uid)),
	}
	val := "0\n"
	if frozen {
		val = "1\n"
	}
	pids := []int{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fail("unsupported", "cgroup dir %s: %v", dir, err)
		}
		for _, e := range entries {
			if !e.IsDir() || !strings.HasPrefix(e.Name(), "pid_") {
				continue
			}
			pid, err := strconv.Atoi(strings.TrimPrefix(e.Name(), "pid_"))
			if err != nil || pid <= 0 {
				continue
			}
			procs, err := os.ReadFile(filepath.Join(dir, e.Name(), "cgroup.procs"))
			if err != nil || strings.TrimSpace(string(procs)) == "" {
				continue
			}
			f, err := os.OpenFile(filepath.Join(dir, e.Name(), "cgroup.freeze"), os.O_WRONLY, 0)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
					continue
				}
				return nil, fail("unsupported", "cgroup freeze: %v", err)
			}
			_, werr := f.WriteString(val)
			cerr := f.Close()
			if werr == nil {
				werr = cerr
			}
			if werr != nil {
				if errors.Is(werr, os.ErrNotExist) || errors.Is(werr, syscall.ESRCH) {
					continue
				}
				return nil, fail("unsupported", "cgroup freeze: %v", werr)
			}
			pids = append(pids, pid)
		}
	}
	slices.Sort(pids)
	pids = slices.Compact(pids)
	return pids, nil
}
