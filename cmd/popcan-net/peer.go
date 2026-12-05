package main

import (
	"bytes"
	"strconv"
)

const (
	devicePackage   = "app.popcan.device"
	maxPackagesList = 8 << 20
)

func packageUID(list []byte, pkg string) (uint32, bool) {
	if len(list) > maxPackagesList {
		return 0, false
	}
	for line := range bytes.SplitSeq(list, []byte("\n")) {
		f := bytes.Fields(line)
		if len(f) < 2 || string(f[0]) != pkg {
			continue
		}
		u, err := strconv.ParseUint(string(f[1]), 10, 32)
		if err != nil || u < firstAppUID {
			return 0, false
		}
		return uint32(u), true
	}
	return 0, false
}

func allowedPeer(uid uint32, list []byte) bool {
	if uid == 0 {
		return true
	}
	app, ok := packageUID(list, devicePackage)
	return ok && uid == app
}
