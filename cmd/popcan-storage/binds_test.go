package main

import (
	"reflect"
	"testing"
)

const table = `566 522 0:66 /user /mnt/user rw shared:1 - tmpfs tmpfs rw
628 566 0:133 / /mnt/user/0/emulated rw shared:2 - fuse /dev/fuse rw
3968 628 253:1 /media/0/Android/data /mnt/user/0/emulated/0/Android/data rw shared:3 - ext4 /dev/vda1 rw
`

const clone10 = `700 566 0:150 / /mnt/user/10/emulated rw shared:4 - fuse /dev/fuse rw
701 700 0:133 /0 /mnt/user/10/emulated/0 rw shared:2 - fuse /dev/fuse rw
`

const clone10AtOwner = "702 628 0:150 /10 /mnt/user/0/emulated/10 rw shared:4 - fuse /dev/fuse rw\n"

func TestPlan(t *testing.T) {
	for _, c := range []struct {
		name, info string
		stale      []staleBind
		missing    []int
	}{
		{"only the owner", table, nil, nil},
		{"a running clone", table + clone10 + clone10AtOwner, nil, nil},
		{"a bind left by a removed clone", table + clone10AtOwner, []staleBind{{10, 702}}, nil},
		{"a bind left from before a restart", table + clone10 + "702 628 0:149 /10 /mnt/user/0/emulated/10 rw - fuse /dev/fuse rw\n", []staleBind{{10, 702}}, nil},
		{"a bind that another clone's stop took", table + clone10, nil, []int{10}},
		{"a clone whose storage is still being set up", table + "700 566 0:150 / /mnt/user/10/emulated rw - fuse /dev/fuse rw\n", nil, nil},
		{"a clone bound to storage the owner had before", table + "700 566 0:150 / /mnt/user/10/emulated rw - fuse f rw\n701 700 0:99 /0 /mnt/user/10/emulated/0 rw - fuse f rw\n", nil, nil},
		{"other views and broken lines", table + "x y\n9 1 0:7 / /mnt/installer/0/emulated/11 rw - fuse f rw\n9 1 0:7 / /mnt/user/0/emulated/11/Android rw - fuse f rw\n", nil, nil},
	} {
		stale, missing := plan(parseMounts(c.info))
		if !reflect.DeepEqual(stale, c.stale) || !reflect.DeepEqual(missing, c.missing) {
			t.Errorf("%s: stale %v, missing %v; want %v, %v", c.name, stale, missing, c.stale, c.missing)
		}
	}
}

func TestMountID(t *testing.T) {
	if id, ok := mountID("pos:\t0\nflags:\t012100000\nmnt_id:\t702\nino:\t1\n"); !ok || id != 702 {
		t.Errorf("mount id %d %v", id, ok)
	}
	if _, ok := mountID("pos:\t0\n"); ok {
		t.Error("a mount id from nothing")
	}
}
