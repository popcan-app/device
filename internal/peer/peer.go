package peer

import (
	"bytes"
	"io"
	"os"
	"strconv"
)

const (
	DevicePackage   = "app.popcan.device"
	PackagesList    = "/data/system/packages.list"
	maxPackagesList = 8 << 20
	firstAppUID     = 10000
	lastAppUID      = 19999
)

func PackageUID(list []byte, pkg string) (uint32, bool) {
	if len(list) > maxPackagesList {
		return 0, false
	}
	for line := range bytes.SplitSeq(list, []byte("\n")) {
		f := bytes.Fields(line)
		if len(f) < 2 || string(f[0]) != pkg {
			continue
		}
		u, err := strconv.ParseUint(string(f[1]), 10, 32)
		if err != nil || u < firstAppUID || u > lastAppUID {
			return 0, false
		}
		return uint32(u), true
	}
	return 0, false
}

// PackageOf is the first package of the list with the app id.
func PackageOf(list []byte, appID uint32) (string, bool) {
	if len(list) > maxPackagesList || appID < firstAppUID || appID > lastAppUID {
		return "", false
	}
	want := []byte(strconv.FormatUint(uint64(appID), 10))
	for line := range bytes.SplitSeq(list, []byte("\n")) {
		if f := bytes.Fields(line); len(f) > 1 && bytes.Equal(f[1], want) {
			return string(f[0]), true
		}
	}
	return "", false
}

func Allowed(uid uint32, list []byte) bool {
	if uid == 0 {
		return true
	}
	app, ok := PackageUID(list, DevicePackage)
	return ok && uid == app
}

func ReadList(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPackagesList+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxPackagesList {
		return nil, os.ErrInvalid
	}
	return b, nil
}
