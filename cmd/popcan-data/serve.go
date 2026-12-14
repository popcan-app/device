package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	maxRequest = maxSQL + 16<<10
	maxImport  = 64 << 30
)

var sqlite3 = "/system/bin/sqlite3"

type request struct {
	Op        string   `json:"op"`
	Package   string   `json:"package,omitempty"`
	User      int      `json:"user,omitempty"`
	ToUser    int      `json:"toUser,omitempty"`
	Parts     []string `json:"parts,omitempty"`
	Cache     bool     `json:"cache,omitempty"`
	Frozen    bool     `json:"frozen,omitempty"`
	Size      int64    `json:"size,omitempty"`
	Part      string   `json:"part,omitempty"`
	From      string   `json:"from,omitempty"`
	To        string   `json:"to,omitempty"`
	Overwrite bool     `json:"overwrite,omitempty"`
	Recursive bool     `json:"recursive,omitempty"`
	Limit     int      `json:"limit,omitempty"`
	Mkdirs    *bool    `json:"mkdirs,omitempty"`
	HasOffset bool     `json:"hasOffset,omitempty"`
	HasSize   bool     `json:"hasSize,omitempty"`
	Watch     bool     `json:"watch,omitempty"`
	queryRequest
	logQuery
	imageRequest
}

type failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (f *failure) Error() string { return f.Code + ": " + f.Message }

func fail(code, format string, a ...any) *failure {
	return &failure{Code: code, Message: fmt.Sprintf(format, a...)}
}

func decodeRequest(line []byte) (request, *failure) {
	var r request
	if len(line) > maxRequest {
		return r, fail("bad_params", "request too large")
	}
	var raw struct {
		Path   *string `json:"path"`
		From   *string `json:"from"`
		To     *string `json:"to"`
		Offset *int64  `json:"offset"`
		Size   *int64  `json:"size"`
	}
	if err := json.Unmarshal(line, &r); err != nil || json.Unmarshal(line, &raw) != nil {
		return r, fail("bad_request", "not a JSON object")
	}
	r.HasOffset = r.HasOffset || raw.Offset != nil
	r.HasSize = r.HasSize || raw.Size != nil
	if r.User < 0 || r.User > maxUser {
		return r, fail("bad_params", "user must be 0 to %d", maxUser)
	}
	switch r.Op {
	case "logs":
		if err := r.logQuery.validate(); err != nil {
			return r, fail("bad_params", "%v", err)
		}
		return r, nil
	case "mcs_standby":
		if r.User <= 0 || r.User > maxUser {
			return r, fail("bad_params", "user must be 1 to %d", maxUser)
		}
		return r, nil
	case "mcs_events":
		return r, nil
	case "list", "stat", "mkdir", "delete", "read", "write":
		part, err := normAppPart(r.Part)
		if err != nil {
			return r, fail("bad_params", "%v", err)
		}
		r.Part = part
		if r.Op != "list" && raw.Path == nil {
			return r, fail("bad_params", "path must be a string")
		}
		if _, _, err := normAppPath(r.Path); err != nil {
			return r, fail("bad_params", "%v", err)
		}
		if (r.Op == "list" || r.Op == "read" || r.Op == "write") && r.Offset < 0 {
			return r, fail("bad_params", "offset must not be negative")
		}
		if r.Op == "read" && r.HasSize && r.Size < 0 {
			return r, fail("bad_params", "size must not be negative")
		}
		if r.Op == "write" && (!r.HasSize || r.Size < 0 || r.Size > maxWrite) {
			return r, fail("bad_params", "size must be 0 to %d bytes", maxWrite)
		}
	case "move":
		part, err := normAppPart(r.Part)
		if err != nil {
			return r, fail("bad_params", "%v", err)
		}
		r.Part = part
		if raw.From == nil || raw.To == nil {
			return r, fail("bad_params", "from and to must be strings")
		}
		if _, _, err := normAppPath(r.From); err != nil {
			return r, fail("bad_params", "%v", err)
		}
		if _, _, err := normAppPath(r.To); err != nil {
			return r, fail("bad_params", "%v", err)
		}
	case "databases", "freeze":
	case "images":
		if r.Since < 0 || r.Max < 0 {
			return r, fail("bad_params", "since and max must not be negative")
		}
	case "image":
		if err := r.imageRequest.validate(r.Op); err != nil {
			return r, fail("bad_params", "%v", err)
		}
	case "query":
		if err := r.queryRequest.validate(); err != nil {
			return r, fail("bad_params", "%v", err)
		}
		if _, err := dbPath(deviceLayout, "x.y", r.DB); err != nil {
			return r, fail("bad_params", "%v", err)
		}
	case "export", "import":
		parts, err := parseParts(r.Parts)
		if err != nil {
			return r, fail("bad_params", "%v", err)
		}
		r.Parts = parts
		if r.Op == "import" && (r.Size <= 0 || r.Size > maxImport) {
			return r, fail("bad_params", "size must be 1 byte to 64 GiB")
		}
	case "clone":
		parts, err := parseParts(r.Parts)
		if err != nil {
			return r, fail("bad_params", "%v", err)
		}
		r.Parts = parts
		if r.ToUser <= 0 || r.ToUser > maxUser || r.ToUser == r.User {
			return r, fail("bad_params", "toUser must be 1 to %d and differ from user", maxUser)
		}
	default:
		return r, fail("unknown_method", "unknown op")
	}
	if r.Package == devicePackage {
		return r, fail("rejected", "the system app's own data is not exported or replaced")
	}
	return r, nil
}

type job struct {
	Req      request `json:"req"`
	UID      int     `json:"uid"`
	Keystore []byte  `json:"keystore,omitempty"`
}

type outcome struct {
	Result   json.RawMessage `json:"result,omitempty"`
	Keystore []byte          `json:"keystore,omitempty"`
	Error    *failure        `json:"error,omitempty"`
}

func runJob(ctx context.Context, j job, l layout, in io.Reader, out io.Writer) (any, []byte, *failure) {
	a := app{Package: j.Req.Package, UID: j.UID}
	switch j.Req.Op {
	case "databases", "freeze":
		dbs, err := findDatabases(l, a.Package)
		if err != nil {
			return nil, nil, fail("internal", "%v", err)
		}
		return map[string]any{"databases": dbs}, nil, nil
	case "query":
		res, f := runQuery(ctx, l, a.Package, j.Req.queryRequest)
		return res, nil, f
	case "images":
		list, err := findImages(l, a.Package, j.Req.Since, j.Req.Max)
		if err != nil {
			return nil, nil, fail("internal", "%v", err)
		}
		return list, nil, nil
	case "image":
		img, f := readImage(l, a.Package, j.Req.Path, j.Req.Offset)
		if f != nil {
			return nil, nil, f
		}
		return img, nil, nil
	case "list":
		res, f := listAppFiles(l, a.Package, j.Req.Part, j.Req.Path, int(j.Req.Offset), j.Req.Limit)
		if f != nil {
			return nil, nil, f
		}
		return res, nil, nil
	case "stat":
		res, f := statAppFile(l, a.Package, j.Req.Part, j.Req.Path)
		if f != nil {
			return nil, nil, f
		}
		return res, nil, nil
	case "mkdir":
		res, f := mkdirAppDir(l, a.Package, j.Req.Part, j.Req.Path, a.owner())
		if f != nil {
			return nil, nil, f
		}
		return res, nil, nil
	case "move":
		res, f := moveAppFile(l, a.Package, j.Req.Part, j.Req.From, j.Req.To, j.Req.Overwrite, a.owner())
		if f != nil {
			return nil, nil, f
		}
		return res, nil, nil
	case "delete":
		res, f := deleteAppFile(l, a.Package, j.Req.Part, j.Req.Path, j.Req.Recursive)
		if f != nil {
			return nil, nil, f
		}
		return res, nil, nil
	case "read":
		var sz *int64
		if j.Req.HasSize {
			v := j.Req.Size
			sz = &v
		}
		if f := readAppFile(out, l, a.Package, j.Req.Part, j.Req.Path, j.Req.Offset, sz); f != nil {
			return nil, nil, f
		}
		return nil, nil, nil
	case "write":
		var off *int64
		if j.Req.HasOffset {
			v := j.Req.Offset
			off = &v
		}
		mkdirs := j.Req.Mkdirs == nil || *j.Req.Mkdirs
		lr := io.LimitReader(in, j.Req.Size)
		res, f := writeAppFile(lr, l, a.Package, j.Req.Part, j.Req.Path, j.Req.Size, off, mkdirs, a.owner())
		_, _ = io.Copy(io.Discard, lr)
		if f != nil {
			return nil, nil, f
		}
		return res, nil, nil
	case "export":
		st, err := exportTar(out, l, a.Package, j.Req.Parts, j.Req.Cache, j.Keystore)
		if err != nil {
			return st, nil, fail("internal", "%v", err)
		}
		return st, nil, nil
	case "import":
		lr := io.LimitReader(in, j.Req.Size)
		st, ks, err := importTar(lr, l, a.Package, j.Req.Parts, a.owner())
		_, _ = io.Copy(io.Discard, lr)
		if err != nil {
			return st, nil, fail("invalid", "%v", err)
		}
		return st, ks, nil
	case "clone_import":
		lr := io.LimitReader(in, maxImport)
		st, ks, err := importTar(lr, l, a.Package, j.Req.Parts, a.owner())
		_, _ = io.Copy(io.Discard, lr)
		if err != nil {
			return st, nil, fail("invalid", "%v", err)
		}
		return st, ks, nil
	case "clone":
		st, f := cloneData(l, l.forUser(j.Req.ToUser), a.Package, j.Req.Parts, j.Req.Cache, a.forUser(j.Req.ToUser).owner())
		return st, nil, f
	}
	return nil, nil, fail("unknown_method", "unknown op")
}

func cloneData(src, dst layout, pkg string, parts []string, cache bool, to owner) (stats, *failure) {
	pr, pw := io.Pipe()
	errCh := make(chan error, 1)
	go func() {
		_, err := exportTar(pw, src, pkg, parts, cache, nil)
		_ = pw.CloseWithError(err)
		errCh <- err
	}()
	st, _, err := importTar(pr, dst, pkg, parts, to)
	_ = pr.Close()
	if expErr := <-errCh; expErr != nil {
		return st, fail("internal", "%v", expErr)
	}
	if err != nil {
		return st, fail("invalid", "%v", err)
	}
	return st, nil
}

func runQuery(ctx context.Context, l layout, pkg string, q queryRequest) (any, *failure) {
	file, err := dbPath(l, pkg, q.DB)
	if err != nil {
		return nil, fail("bad_params", "%v", err)
	}
	if !isSQLite(file) {
		return nil, fail("not_found", "no SQLite database at %s", q.DB)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(q.TimeoutMs)*time.Millisecond)
	defer cancel()
	res, msg, f := sqliteRun(ctx, file, q)
	if f == nil && (strings.Contains(msg, "readonly database") && !exists(file+"-shm") || strings.Contains(msg, "database is locked")) {
		res, msg, f = sqliteRun(ctx, immutableURI(file), q)
		res.Immutable = true
	}
	if f != nil {
		return nil, f
	}
	if msg != "" {
		return nil, fail("rejected", "%s", msg)
	}
	return res, nil
}

func immutableURI(file string) string {
	return "file:" + (&url.URL{Path: file}).EscapedPath() + "?immutable=1"
}

func childEnv() []string {
	env := []string{"PATH=/system/bin"}
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "ANDROID_") {
			env = append(env, e)
		}
	}
	return env
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func sqliteRun(ctx context.Context, file string, q queryRequest) (queryResult, string, *failure) {
	cmd := exec.CommandContext(ctx, sqlite3, sqliteArgs(file, q.SQL)...)
	var stderr strings.Builder
	cmd.Stderr = &limited{w: &stderr, n: 4096}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return queryResult{}, "", fail("internal", "%v", err)
	}
	if err := cmd.Start(); err != nil {
		return queryResult{}, "", fail("unsupported", "sqlite3: %v", err)
	}
	res, perr := parseRows(stdout, q.MaxRows, q.MaxBytes)
	if res.Truncated {
		_ = cmd.Process.Kill()
	}
	werr := cmd.Wait()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return res, "", fail("timeout", "the query ran longer than %d ms", q.TimeoutMs)
	case perr != nil:
		return res, "", fail("internal", "%v", perr)
	case werr != nil && !res.Truncated:
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = werr.Error()
		}
		return res, msg, nil
	}
	return res, "", nil
}

type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		l.n -= k
		_, _ = l.w.Write(p[:k])
	}
	return len(p), nil
}
