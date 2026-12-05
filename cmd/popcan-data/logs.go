package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxLogEntries = 5000
	maxLogBytes   = 4 << 20
	maxLogUIDs    = 64
	maxLogTags    = 32
)

var logBuffers = []string{"main", "radio", "events", "system", "crash", "stats", "security", "kernel"}

var levelNames = map[byte]string{2: "V", 3: "D", 4: "I", 5: "W", 6: "E", 7: "F", 8: "S"}

type logQuery struct {
	UIDs    []int    `json:"uids,omitempty"`
	PID     int      `json:"pid,omitempty"`
	Since   int64    `json:"since,omitempty"`
	Max     int      `json:"max,omitempty"`
	Level   string   `json:"level,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	Buffers []string `json:"buffers,omitempty"`
	Follow  bool     `json:"follow,omitempty"`
	Tail    int      `json:"tail,omitempty"`
}

type logEntry struct {
	Time    int64  `json:"time"`
	PID     int32  `json:"pid"`
	TID     uint32 `json:"tid"`
	UID     uint32 `json:"uid"`
	Level   string `json:"level"`
	Tag     string `json:"tag"`
	Message string `json:"message"`
	Buffer  string `json:"buffer"`
}

func levelValue(l string) (byte, bool) {
	for k, v := range levelNames {
		if v == l {
			return k, true
		}
	}
	return 0, false
}

func (q *logQuery) validate() error {
	if len(q.UIDs) > maxLogUIDs {
		return fmt.Errorf("at most %d uids", maxLogUIDs)
	}
	for _, u := range q.UIDs {
		if u < 0 || u > 1<<30 {
			return errors.New("uid out of range")
		}
	}
	if q.PID < 0 {
		return errors.New("pid out of range")
	}
	if q.Since < 0 {
		return errors.New("since out of range")
	}
	if q.Max <= 0 {
		q.Max = 500
	}
	if q.Max > maxLogEntries {
		q.Max = maxLogEntries
	}
	if q.Tail < 0 || q.Tail > maxLogEntries {
		return fmt.Errorf("tail 0 to %d", maxLogEntries)
	}
	if q.Level == "" {
		q.Level = "V"
	}
	if _, ok := levelValue(q.Level); !ok {
		return errors.New("level must be one of V, D, I, W, E, F")
	}
	if len(q.Tags) > maxLogTags {
		return fmt.Errorf("at most %d tags", maxLogTags)
	}
	for _, t := range q.Tags {
		if t == "" || len(t) > 128 || strings.ContainsAny(t, "\x00\n") {
			return errors.New("tags must be 1 to 128 characters")
		}
	}
	if len(q.Buffers) == 0 {
		q.Buffers = []string{"main", "system", "crash"}
	}
	for _, b := range q.Buffers {
		if !slices.Contains(logBuffers, b) || b == "events" || b == "stats" || b == "security" {
			return fmt.Errorf("buffer %q: main, radio, system, crash or kernel", b)
		}
	}
	return nil
}

func logcatArgs(q logQuery, now time.Time) []string {
	a := []string{"-B", "-b", strings.Join(q.Buffers, ",")}
	if !q.Follow {
		a = append(a, "-d")
	}
	switch {
	case q.Since > 0:
		a = append(a, "-T", fmt.Sprintf("%d.%03d", q.Since/1000, q.Since%1000))
	case q.Follow && q.Tail > 0:
		a = append(a, "-T", strconv.Itoa(q.Tail))
	case q.Follow:
		ms := now.UnixMilli()
		a = append(a, "-T", fmt.Sprintf("%d.%03d", ms/1000, ms%1000))
	}
	if len(q.UIDs) > 0 {
		s := make([]string, len(q.UIDs))
		for i, u := range q.UIDs {
			s[i] = strconv.Itoa(u)
		}
		a = append(a, "--uid="+strings.Join(s, ","))
	}
	if q.PID > 0 {
		a = append(a, "--pid="+strconv.Itoa(q.PID))
	}
	return a
}

func readEntry(r *bufio.Reader) (logEntry, error) {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return logEntry{}, err
	}
	n := int(binary.LittleEndian.Uint16(h[0:2]))
	hdr := int(binary.LittleEndian.Uint16(h[2:4]))
	if hdr < 24 || hdr > 128 {
		return logEntry{}, fmt.Errorf("unexpected header size %d", hdr)
	}
	b := make([]byte, hdr-4+n)
	if _, err := io.ReadFull(r, b); err != nil {
		return logEntry{}, err
	}
	e := logEntry{
		PID:  int32(binary.LittleEndian.Uint32(b[0:4])),
		TID:  binary.LittleEndian.Uint32(b[4:8]),
		Time: int64(binary.LittleEndian.Uint32(b[8:12]))*1000 + int64(binary.LittleEndian.Uint32(b[12:16]))/1e6,
	}
	lid := binary.LittleEndian.Uint32(b[16:20])
	if int(lid) < len(logBuffers) {
		e.Buffer = logBuffers[lid]
	}
	if hdr >= 28 {
		e.UID = binary.LittleEndian.Uint32(b[20:24])
	}
	p := b[hdr-4:]
	if len(p) == 0 {
		return e, nil
	}
	e.Level = levelNames[p[0]]
	if e.Level == "" {
		e.Level = "?"
	}
	p = p[1:]
	if i := strings.IndexByte(string(p), 0); i >= 0 {
		e.Tag = string(p[:i])
		p = p[i+1:]
	}
	e.Message = strings.TrimRight(string(p), "\x00\n")
	return e, nil
}

func (q logQuery) match(e logEntry) bool {
	min, _ := levelValue(q.Level)
	lv, ok := levelValue(e.Level)
	if ok && lv < min {
		return false
	}
	if q.Since > 0 && e.Time < q.Since {
		return false
	}
	if len(q.UIDs) > 0 && !slices.Contains(q.UIDs, int(e.UID)) {
		return false
	}
	if q.PID > 0 && int(e.PID) != q.PID {
		return false
	}
	if len(q.Tags) > 0 && !slices.Contains(q.Tags, e.Tag) {
		return false
	}
	return true
}

func collect(r io.Reader, q logQuery) ([]logEntry, bool, error) {
	br := bufio.NewReaderSize(r, 1<<16)
	var ring []logEntry
	truncated := false
	for {
		e, err := readEntry(br)
		if err == io.EOF || errors.Is(err, io.ErrUnexpectedEOF) {
			break
		}
		if err != nil {
			return nil, false, err
		}
		if !q.match(e) {
			continue
		}
		if len(ring) == q.Max {
			ring = ring[1:]
			truncated = true
		}
		ring = append(ring, e)
	}
	size := 0
	for i := len(ring) - 1; i >= 0; i-- {
		size += len(ring[i].Message) + len(ring[i].Tag) + 96
		if size > maxLogBytes {
			return ring[i+1:], true, nil
		}
	}
	return ring, truncated, nil
}
