package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	downloadsPackage = "com.android.providers.downloads"
	downloadsService = downloadsPackage + "/.DownloadJobService"
	perUser          = 100000
	firstApp         = 10000
)

type downloads struct {
	run func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func androidDownloads() *downloads {
	return &downloads{run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
		c := exec.CommandContext(ctx, "/system/bin/"+name, args...)
		c.WaitDelay = time.Second
		return c.Output()
	}}
}

type waitingDownload struct {
	id, user, app int
	download      bool
	delayed       bool
}

func parseUID(s string) (int, bool) {
	rest, ok := strings.CutPrefix(s, "u")
	if !ok {
		return 0, false
	}
	u, a, ok := strings.Cut(rest, "a")
	user, err := strconv.Atoi(u)
	app, err2 := strconv.Atoi(a)
	return user*perUser + firstApp + app, ok && err == nil && err2 == nil && user >= 0 && app >= 0
}

func waitingDownloads(dump []byte) []waitingDownload {
	var out []waitingDownload
	var j *waitingDownload
	add := func() {
		if j != nil && j.download && j.delayed && j.app > 0 {
			out = append(out, *j)
		}
		j = nil
	}
	in := bufio.NewScanner(bytes.NewReader(dump))
	in.Buffer(nil, len(dump)+1)
	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		if head, ok := strings.CutPrefix(line, "JOB "); ok {
			add()
			uid, id, _ := strings.Cut(strings.TrimPrefix(head, "#"), "/")
			id, _, _ = strings.Cut(id, ":")
			provider, ok := parseUID(uid)
			n, err := strconv.Atoi(id)
			if ok && err == nil {
				j = &waitingDownload{id: n, user: provider / perUser}
			}
			continue
		}
		if j == nil {
			continue
		}
		if line == "" {
			add()
			continue
		}
		if source, ok := strings.CutPrefix(line, "Source: uid="); ok {
			uid, _, _ := strings.Cut(source, " ")
			j.app, _ = parseUID(uid)
		}
		j.download = j.download || line == "Service: "+downloadsService
		j.delayed = j.delayed || strings.HasPrefix(line, "Minimum latency: ")
	}
	add()
	return out
}

func (d *downloads) retry(ctx context.Context, uids []int) (any, error) {
	if len(uids) == 0 {
		return nil, &failure{"bad_params", "uids: required"}
	}
	dump, err := d.run(ctx, "dumpsys", "jobscheduler", downloadsPackage)
	if err != nil {
		return nil, &failure{"internal", "jobscheduler: " + err.Error()}
	}
	started := 0
	for _, j := range waitingDownloads(dump) {
		if !slices.Contains(uids, j.app) {
			continue
		}
		if _, err := d.run(ctx, "cmd", "jobscheduler", "run", "-u", strconv.Itoa(j.user), downloadsPackage, strconv.Itoa(j.id)); err == nil {
			started++
		} else if ctx.Err() != nil {
			return nil, &failure{"timeout", fmt.Sprintf("%d downloads started before the time ran out", started)}
		}
	}
	return map[string]int{"started": started}, nil
}
