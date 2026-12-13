//go:build linux

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	maxConns = 8
	aidLog   = 1007
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "worker" {
		worker()
		return
	}
	socket := flag.String("socket", "popcan.data", "abstract socket name")
	packages := flag.String("packages", "/data/system/packages.list", "package list naming apps and the system app's uid")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("popcan-data: ")
	self, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: "@" + *socket, Net: "unix"})
	if err != nil {
		log.Fatal(err)
	}
	slots := make(chan struct{}, maxConns)
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			log.Fatal(err)
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		go func() {
			defer func() { <-slots }()
			defer c.Close()
			uid, ok := peerUID(c)
			if !ok {
				return
			}
			list, _ := readCapped(*packages, maxPackagesList)
			if !allowedPeer(uid, list) {
				log.Printf("refused peer uid %d", uid)
				return
			}
			s := &session{conn: c, self: self, packages: *packages}
			s.serve()
		}()
	}
}

type session struct {
	conn     *net.UnixConn
	self     string
	packages string
	in       *bufio.Reader
}

func (s *session) reply(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		b = []byte(`{"ok":false,"error":{"code":"internal","message":"encode"}}`)
	}
	_, err = s.conn.Write(append(b, '\n'))
	return err
}

func (s *session) failed(f *failure) { _ = s.reply(map[string]any{"ok": false, "error": f}) }

func ok(result any) map[string]any {
	m := map[string]any{"ok": true}
	if result == nil {
		return m
	}
	b, _ := json.Marshal(result)
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) == nil {
		for k, v := range fields {
			m[k] = v
		}
	}
	return m
}

func (s *session) serve() {
	_ = s.conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	s.in = bufio.NewReaderSize(s.conn, 64<<10)
	line, err := readLine(s.in, maxRequest)
	if err != nil {
		return
	}
	_ = s.conn.SetReadDeadline(time.Time{})
	req, f := decodeRequest(line)
	if f != nil {
		s.failed(f)
		return
	}
	if req.Op == "logs" {
		s.logs(req.logQuery)
		return
	}
	list, _ := readCapped(s.packages, maxPackagesList)
	a, err := lookup(list, req.Package)
	if errors.Is(err, errNotInstalled) {
		s.failed(fail("not_found", "%s is not installed", req.Package))
		return
	} else if err != nil {
		s.failed(fail("bad_params", "%v", err))
		return
	}
	target := a.forUser(req.User)
	switch req.Op {
	case "freeze":
		pids, f := freezeUID("/sys/fs/cgroup", target.UID, req.Frozen)
		if f != nil {
			s.failed(f)
			return
		}
		_ = s.reply(ok(map[string]any{"pids": pids}))
	case "databases", "query", "images", "image":
		out, f := s.work(job{Req: req, UID: target.UID}, target, nil, nil)
		if f != nil {
			s.failed(f)
			return
		}
		_ = s.reply(ok(out))
	case "export":
		if s.reply(ok(nil)) != nil {
			return
		}
		if _, f := s.work(job{Req: req, UID: target.UID}, target, nil, s.conn); f != nil {
			log.Printf("export %s: %s", target.Package, f.Message)
		}
	case "import":
		if s.reply(ok(nil)) != nil {
			return
		}
		pr, pw, err := os.Pipe()
		if err != nil {
			s.failed(fail("internal", "%v", err))
			return
		}
		go func() {
			_, _ = io.CopyN(pw, s.in, req.Size)
			pw.Close()
		}()
		out, f := s.work(job{Req: req, UID: target.UID}, target, pr, nil)
		pr.Close()
		if f == nil {
			relabel(deviceLayout.forUser(req.User), target.Package, req.Parts)
		}
		if f != nil {
			s.failed(f)
			return
		}
		_ = s.reply(ok(out))
	case "clone":
		pr, pw, err := os.Pipe()
		if err != nil {
			s.failed(fail("internal", "%v", err))
			return
		}
		expCh := make(chan *failure, 1)
		expReq := request{Op: "export", Package: req.Package, User: req.User, Parts: req.Parts, Cache: req.Cache}
		go func() {
			_, ef := s.work(job{Req: expReq, UID: target.UID}, target, nil, pipeConn(pw))
			_ = pw.Close()
			expCh <- ef
		}()
		dst := a.forUser(req.ToUser)
		impReq := request{Op: "clone_import", Package: req.Package, User: req.ToUser, Parts: req.Parts}
		out, f := s.work(job{Req: impReq, UID: dst.UID}, dst, pr, nil)
		pr.Close()
		ef := <-expCh
		if f == nil && ef != nil {
			f = ef
		}
		if f == nil {
			relabel(deviceLayout.forUser(req.ToUser), dst.Package, req.Parts)
		}
		if f != nil {
			s.failed(f)
			return
		}
		_ = s.reply(ok(out))
	}
}

func readLine(r *bufio.Reader, max int) ([]byte, error) {
	var b []byte
	for {
		chunk, err := r.ReadSlice('\n')
		b = append(b, chunk...)
		if len(b) > max {
			return nil, errors.New("line too long")
		}
		if err == nil {
			return b[:len(b)-1], nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

type fileOut interface {
	File() (*os.File, error)
}

type osPipeFile struct{ f *os.File }

func (p osPipeFile) File() (*os.File, error) {
	fd, err := unix.Dup(int(p.f.Fd()))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), p.f.Name()), nil
}

func pipeConn(f *os.File) fileOut { return osPipeFile{f} }

func (s *session) work(j job, a app, in *os.File, out fileOut) (json.RawMessage, *failure) {
	jr, jw, err := os.Pipe()
	if err != nil {
		return nil, fail("internal", "%v", err)
	}
	rr, rw, err := os.Pipe()
	if err != nil {
		jr.Close()
		jw.Close()
		return nil, fail("internal", "%v", err)
	}
	cmd := exec.Command(s.self, "worker")
	cmd.ExtraFiles = []*os.File{jr, rw}
	cmd.Stderr = os.Stderr
	cmd.Env = childEnv()
	cmd.Dir = "/"
	if in != nil {
		cmd.Stdin = in
	}
	if out != nil {
		f, err := out.File()
		if err != nil {
			return nil, fail("internal", "%v", err)
		}
		defer f.Close()
		cmd.Stdout = f
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{
			Uid:    uint32(a.UID),
			Gid:    uint32(a.UID),
			Groups: workerGroups(a, j.Req.Op, j.Req.Parts),
		},
		Pdeathsig: syscall.SIGKILL,
	}
	err = cmd.Start()
	jr.Close()
	rw.Close()
	if err != nil {
		jw.Close()
		rr.Close()
		return nil, fail("internal", "worker: %v", err)
	}
	_ = json.NewEncoder(jw).Encode(j)
	jw.Close()
	b, _ := io.ReadAll(io.LimitReader(rr, maxQueryBytes+1<<20))
	rr.Close()
	werr := cmd.Wait()
	var o outcome
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, fail("internal", "worker ended without a result: %v", werr)
	}
	if o.Error != nil {
		return nil, o.Error
	}
	return o.Result, nil
}

func worker() {
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		os.Exit(1)
	}
	jf := os.NewFile(3, "job")
	rf := os.NewFile(4, "result")
	var j job
	var o outcome
	if err := json.NewDecoder(io.LimitReader(jf, maxRequest+1024)).Decode(&j); err != nil {
		o.Error = fail("internal", "job: %v", err)
	} else {
		res, f := runJob(context.Background(), j, deviceLayout.forUser(j.Req.User), os.Stdin, os.Stdout)
		o.Error = f
		if res != nil {
			o.Result, _ = json.Marshal(res)
		}
	}
	_ = json.NewEncoder(rf).Encode(o)
	rf.Close()
	if o.Error != nil {
		os.Exit(1)
	}
}

func (s *session) logs(q logQuery) {
	cmd := exec.Command("/system/bin/logcat", logcatArgs(q, time.Now())...)
	cmd.Env = childEnv()
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{Uid: aidLog, Gid: aidLog, Groups: []uint32{aidLog}},
		Pdeathsig:  syscall.SIGKILL,
	}
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		s.failed(fail("internal", "logcat: %v", err))
		return
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	if !q.Follow {
		entries, truncated, err := collect(out, q)
		if err != nil {
			s.failed(fail("internal", "logcat: %v", err))
			return
		}
		if entries == nil {
			entries = []logEntry{}
		}
		_ = s.reply(map[string]any{"ok": true, "entries": entries, "truncated": truncated})
		return
	}
	if s.reply(ok(nil)) != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_, _ = io.Copy(io.Discard, s.in)
		cancel()
		_ = cmd.Process.Kill()
	}()
	br := bufio.NewReaderSize(out, 1<<16)
	enc := json.NewEncoder(s.conn)
	for ctx.Err() == nil {
		e, err := readEntry(br)
		if err != nil {
			return
		}
		if !q.match(e) {
			continue
		}
		_ = s.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if enc.Encode(e) != nil {
			return
		}
	}
}

func relabel(l layout, pkg string, parts []string) {
	if _, err := os.Stat("/sys/fs/selinux/enforce"); err != nil {
		return
	}
	args := []string{"-R", "-F"}
	for _, p := range parts {
		args = append(args, l.root(p, pkg))
	}
	if err := exec.Command("/system/bin/restorecon", args...).Run(); err != nil {
		log.Printf("restorecon %s: %v", pkg, err)
	}
}

func peerUID(c *net.UnixConn) (uint32, bool) {
	raw, err := c.SyscallConn()
	if err != nil {
		return 0, false
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil || cerr != nil {
		return 0, false
	}
	return cred.Uid, true
}

func readCapped(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, os.ErrInvalid
	}
	return b, nil
}
