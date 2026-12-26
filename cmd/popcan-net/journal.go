package main

import (
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	logTag      = "popcan-net"
	firstLines  = 16
	recentLines = 48
	maxKeptLine = 1000
)

type logLine struct {
	Time    int64  `json:"time"`
	Message string `json:"message"`
}

type journal struct {
	mu            sync.Mutex
	first, recent []logLine
}

func (j *journal) Write(p []byte) (int, error) {
	s := strings.TrimPrefix(strings.TrimRight(string(p), "\n"), logTag+": ")
	l := logLine{time.Now().UnixMilli(), strings.ToValidUTF8(s[:min(len(s), maxKeptLine)], "")}
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.first) < firstLines {
		j.first = append(j.first, l)
		return len(p), nil
	}
	if len(j.recent) == recentLines {
		j.recent = slices.Delete(j.recent, 0, 1)
	}
	j.recent = append(j.recent, l)
	return len(p), nil
}

func (j *journal) lines() []logLine {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append(append([]logLine{}, j.first...), j.recent...)
}
