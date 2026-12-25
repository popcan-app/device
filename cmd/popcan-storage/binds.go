package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const users = "/mnt/user"

var userPath = regexp.MustCompile(`^/mnt/user/(\d{1,5})/emulated(?:/(\d{1,5}))?$`)

type mount struct {
	id   int
	dev  string
	path string
}

type staleBind struct {
	user int
	id   int
}

func parseMounts(info string) []mount {
	var out []mount
	for line := range strings.Lines(info) {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		id, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		out = append(out, mount{id: id, dev: f[2], path: f[4]})
	}
	return out
}

func plan(mounts []mount) (stale []staleBind, missing []int) {
	own, atOwner, ownerAt := map[int]mount{}, map[int]mount{}, map[int]mount{}
	for _, m := range mounts {
		p := userPath.FindStringSubmatch(m.path)
		if p == nil {
			continue
		}
		user, _ := strconv.Atoi(p[1])
		if p[2] == "" {
			own[user] = m
			continue
		}
		of, _ := strconv.Atoi(p[2])
		switch {
		case user == 0 && of != 0:
			atOwner[of] = m
		case user != 0 && of == 0:
			ownerAt[user] = m
		}
	}
	for user, m := range atOwner {
		if own[user].dev != m.dev {
			stale = append(stale, staleBind{user, m.id})
		}
	}
	for user, m := range ownerAt {
		_, bound := atOwner[user]
		_, runs := own[user]
		if !bound && runs && m.dev == own[0].dev {
			missing = append(missing, user)
		}
	}
	slices.SortFunc(stale, func(a, b staleBind) int { return a.user - b.user })
	slices.Sort(missing)
	return stale, missing
}

func ownPath(user int) string {
	u := strconv.Itoa(user)
	return users + "/" + u + "/emulated/" + u
}

func atOwnerPath(user int) string {
	return users + "/0/emulated/" + strconv.Itoa(user)
}

func mountID(fdinfo string) (int, bool) {
	for line := range strings.Lines(fdinfo) {
		if v, ok := strings.CutPrefix(line, "mnt_id:"); ok {
			id, err := strconv.Atoi(strings.TrimSpace(v))
			return id, err == nil
		}
	}
	return 0, false
}
