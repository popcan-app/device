package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

const (
	maxSQL          = 64 << 10
	maxQueryRows    = 10000
	maxQueryBytes   = 8 << 20
	maxQueryTimeout = 30000
	maxDatabases    = 200
	maxScanned      = 20000
)

var sqliteMagic = []byte("SQLite format 3\x00")

type queryRequest struct {
	DB        string `json:"db"`
	SQL       string `json:"sql"`
	MaxRows   int    `json:"maxRows,omitempty"`
	MaxBytes  int    `json:"maxBytes,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type queryResult struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
	Immutable bool     `json:"immutable,omitempty"`
}

func (q *queryRequest) validate() error {
	if q.SQL == "" || len(q.SQL) > maxSQL || strings.ContainsRune(q.SQL, 0) {
		return fmt.Errorf("sql must be 1 to %d bytes", maxSQL)
	}
	if strings.HasPrefix(strings.TrimSpace(q.SQL), ".") {
		return errors.New("sql must not start with a dot command")
	}
	if q.MaxRows <= 0 {
		q.MaxRows = 500
	}
	q.MaxRows = min(q.MaxRows, maxQueryRows)
	if q.MaxBytes <= 0 {
		q.MaxBytes = 1 << 20
	}
	q.MaxBytes = min(q.MaxBytes, maxQueryBytes)
	if q.TimeoutMs <= 0 {
		q.TimeoutMs = 5000
	}
	q.TimeoutMs = min(q.TimeoutMs, maxQueryTimeout)
	return nil
}

func dbPath(l layout, pkg, db string) (string, error) {
	if db == "" || len(db) > maxName || strings.ContainsRune(db, 0) {
		return "", errors.New("db must name a database")
	}
	if !strings.Contains(db, "/") {
		db = "data/databases/" + db
	}
	part, segs, err := splitName(db, []string{"data", "user_de"})
	if err != nil || len(segs) == 0 {
		return "", errors.New("db must be a path from appdata.databases or a file name in databases/")
	}
	return l.root(part, pkg) + "/" + path.Join(segs...), nil
}

func sqliteArgs(file, sql string) []string {
	return []string{"-safe", "-readonly", "-bail", "-batch", "-json", "-cmd", ".timeout 2000", "-cmd", "PRAGMA query_only=1;", file, " " + sql}
}

func parseRows(r io.Reader, maxRows, maxBytes int) (queryResult, error) {
	res := queryResult{Columns: []string{}, Rows: [][]any{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxBytes+1)
	total := 0
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		total += len(line)
		if total > maxBytes {
			res.Truncated = true
			return res, nil
		}
		line = bytes.TrimPrefix(line, []byte("["))
		line = bytes.TrimSuffix(line, []byte(","))
		line = bytes.TrimSuffix(line, []byte("]"))
		if len(line) == 0 {
			continue
		}
		cols, vals, err := orderedObject(line)
		if err != nil {
			return res, fmt.Errorf("unexpected sqlite3 output: %w", err)
		}
		if len(res.Rows) == 0 {
			res.Columns = cols
		}
		if len(res.Rows) == maxRows {
			res.Truncated = true
			return res, nil
		}
		res.Rows = append(res.Rows, vals)
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			res.Truncated = true
			return res, nil
		}
		return res, err
	}
	return res, nil
}

func orderedObject(b []byte) ([]string, []any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	t, err := d.Token()
	if err != nil {
		return nil, nil, err
	}
	if t != json.Delim('{') {
		return nil, nil, errors.New("not an object")
	}
	var cols []string
	var vals []any
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil, nil, err
		}
		key, ok := k.(string)
		if !ok {
			return nil, nil, errors.New("bad key")
		}
		var v any
		if err := d.Decode(&v); err != nil {
			return nil, nil, err
		}
		cols = append(cols, key)
		vals = append(vals, v)
	}
	if _, err := d.Token(); err != nil {
		return nil, nil, err
	}
	return cols, vals, nil
}

type database struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
	WAL   bool   `json:"wal"`
}

func findDatabases(l layout, pkg string) ([]database, error) {
	var out []database
	scanned := 0
	var walk func(part, dir, rel string, depth int) error
	walk = func(part, dir, rel string, depth int) error {
		if depth > 6 || len(out) >= maxDatabases {
			return nil
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			if depth == 0 && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		for _, e := range entries {
			scanned++
			if scanned > maxScanned || len(out) >= maxDatabases {
				return nil
			}
			name := e.Name()
			child := path.Join(rel, name)
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			if e.IsDir() {
				if depth == 0 && isCacheDir(name) {
					continue
				}
				if err := walk(part, dir+"/"+name, child, depth+1); err != nil {
					return err
				}
				continue
			}
			if !e.Type().IsRegular() || strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm") || strings.HasSuffix(name, "-journal") {
				continue
			}
			if !isSQLite(dir + "/" + name) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			_, werr := os.Lstat(dir + "/" + name + "-wal")
			out = append(out, database{Path: part + "/" + child, Size: info.Size(), Mtime: info.ModTime().UnixMilli(), WAL: werr == nil})
		}
		return nil
	}
	for _, part := range []string{"data", "user_de"} {
		if err := walk(part, l.root(part, pkg), "", 0); err != nil {
			return out, err
		}
	}
	if out == nil {
		out = []database{}
	}
	return out, nil
}

func isSQLite(p string) bool {
	f, err := os.OpenFile(p, os.O_RDONLY|nofollow, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	b := make([]byte, len(sqliteMagic))
	if _, err := io.ReadFull(f, b); err != nil {
		return false
	}
	return bytes.Equal(b, sqliteMagic)
}
