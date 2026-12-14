package main

import (
	"bytes"
	"errors"
	"regexp"
	"slices"
	"strconv"
)

const (
	devicePackage   = "app.popcan.device"
	maxPackagesList = 8 << 20
	firstAppUID     = 10000
	lastAppUID      = 19999
	perUserRange    = 100000
	maxUser         = 999
	cacheGIDOffset  = 10000
	extDataRW       = 1078
	extObbRW        = 1079
	mediaRW         = 1023
	everybody       = 9997
)

var packageName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)

type app struct {
	Package string
	UID     int
}

func (a app) forUser(u int) app {
	if u <= 0 {
		return a
	}
	return app{Package: a.Package, UID: u*perUserRange + a.UID}
}

func (a app) cacheGID() int { return a.UID + cacheGIDOffset }

func workerGroups(a app, op string, parts []string, part string) []uint32 {
	g := []uint32{uint32(a.cacheGID())}
	switch op {
	case "export", "import", "clone_import":
		if slices.Contains(parts, "external") || slices.Contains(parts, "obb") {
			g = append(g, mediaRW, extDataRW, extObbRW, everybody)
		}
	case "list", "stat", "mkdir", "move", "delete", "read", "write":
		if part == "external" || part == "obb" {
			g = append(g, mediaRW, extDataRW, extObbRW, everybody)
		}
	}
	return g
}

func lookup(list []byte, pkg string) (app, error) {
	if len(pkg) > 255 || !packageName.MatchString(pkg) {
		return app{}, errors.New("not a package name")
	}
	if len(list) > maxPackagesList {
		return app{}, errors.New("package list too large")
	}
	for line := range bytes.SplitSeq(list, []byte("\n")) {
		f := bytes.Fields(line)
		if len(f) < 2 || string(f[0]) != pkg {
			continue
		}
		u, err := strconv.Atoi(string(f[1]))
		if err != nil {
			return app{}, errors.New("malformed package list")
		}
		if u < firstAppUID || u > lastAppUID {
			return app{}, errors.New("not an app of user 0")
		}
		return app{Package: pkg, UID: u}, nil
	}
	return app{}, errNotInstalled
}

var errNotInstalled = errors.New("not installed")

func allowedPeer(uid uint32, list []byte) bool {
	if uid == 0 {
		return true
	}
	a, err := lookup(list, devicePackage)
	return err == nil && uint32(a.UID) == uid
}
