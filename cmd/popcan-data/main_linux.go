//go:build linux

package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	maxConns       = 12
	aidLog         = 1007
	aidKeystore    = 1017
	aidInet        = 3003
	gmsPackage     = "com.google.android.gms"
	mcsAddr        = "mtalk.google.com:5228"
	maxMCSWatchers = 256
	mcsExitNoCreds = 2
)

func init() {
	setKeystoreCred = func(cmd *exec.Cmd, dbFile string) {
		if dbFile == keystoreDB && os.Geteuid() == 0 {
			cmd.SysProcAttr = &syscall.SysProcAttr{
				Credential: &syscall.Credential{
					Uid:    aidKeystore,
					Gid:    aidKeystore,
					Groups: []uint32{aidKeystore},
				},
				Pdeathsig: syscall.SIGKILL,
			}
		}
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "worker" {
		worker()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "mcs-worker" {
		mcsWorker()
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
	hub := newMCSHub(self, *packages)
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
			s := &session{conn: c, self: self, packages: *packages, hub: hub}
			s.serve()
		}()
	}
}

type session struct {
	conn     *net.UnixConn
	self     string
	packages string
	hub      *mcsHub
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
	if req.Op == "mcs_standby" {
		s.mcsStandby(req.User, req.Watch)
		return
	}
	if req.Op == "mcs_events" {
		s.mcsEvents()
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
	case "databases", "query", "images", "image", "list", "stat", "mkdir", "move", "delete":
		out, _, f := s.work(job{Req: req, UID: target.UID}, target, nil, nil)
		if f != nil {
			s.failed(f)
			return
		}
		if req.Op == "mkdir" || req.Op == "move" {
			relabel(deviceLayout.forUser(req.User), target.Package, []string{req.Part})
		}
		_ = s.reply(ok(out))
	case "read":
		if _, _, f := s.work(job{Req: req, UID: target.UID}, target, nil, s.conn); f != nil {
			s.failed(f)
		}
	case "write":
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
		out, _, f := s.work(job{Req: req, UID: target.UID}, target, pr, nil)
		pr.Close()
		if f == nil {
			relabel(deviceLayout.forUser(req.User), target.Package, []string{req.Part})
		}
		if f != nil {
			s.failed(f)
			return
		}
		_ = s.reply(ok(out))
	case "export":
		var ks []byte
		if slices.Contains(req.Parts, "keystore") {
			var err error
			ks, err = exportKeystore(context.Background(), keystoreDB, target.UID)
			if err != nil {
				s.failed(fail("internal", "keystore: %v", err))
				return
			}
		}
		if s.reply(ok(nil)) != nil {
			return
		}
		if _, _, f := s.work(job{Req: req, UID: target.UID, Keystore: ks}, target, nil, s.conn); f != nil {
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
		out, ks, f := s.work(job{Req: req, UID: target.UID}, target, pr, nil)
		pr.Close()
		if f == nil {
			relabel(deviceLayout.forUser(req.User), target.Package, req.Parts)
			if slices.Contains(req.Parts, "keystore") {
				if err := importKeystore(context.Background(), keystoreDB, target.UID, ks); err != nil {
					f = fail("internal", "keystore: %v", err)
				}
			}
		}
		if f != nil {
			s.failed(f)
			return
		}
		_ = s.reply(ok(out))
	case "clone":
		var ks []byte
		if slices.Contains(req.Parts, "keystore") {
			var err error
			ks, err = exportKeystore(context.Background(), keystoreDB, target.UID)
			if err != nil {
				s.failed(fail("internal", "keystore: %v", err))
				return
			}
		}
		pr, pw, err := os.Pipe()
		if err != nil {
			s.failed(fail("internal", "%v", err))
			return
		}
		expCh := make(chan *failure, 1)
		expReq := request{Op: "export", Package: req.Package, User: req.User, Parts: req.Parts, Cache: req.Cache}
		go func() {
			_, _, ef := s.work(job{Req: expReq, UID: target.UID}, target, nil, pipeConn(pw))
			_ = pw.Close()
			expCh <- ef
		}()
		dst := a.forUser(req.ToUser)
		impReq := request{Op: "clone_import", Package: req.Package, User: req.ToUser, Parts: req.Parts}
		out, _, f := s.work(job{Req: impReq, UID: dst.UID}, dst, pr, nil)
		pr.Close()
		ef := <-expCh
		if f == nil && ef != nil {
			f = ef
		}
		if f == nil {
			relabel(deviceLayout.forUser(req.ToUser), dst.Package, req.Parts)
			if slices.Contains(req.Parts, "keystore") {
				if err := importKeystore(context.Background(), keystoreDB, dst.UID, ks); err != nil {
					f = fail("internal", "keystore: %v", err)
				}
			}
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

func (s *session) work(j job, a app, in *os.File, out fileOut) (json.RawMessage, []byte, *failure) {
	jr, jw, err := os.Pipe()
	if err != nil {
		return nil, nil, fail("internal", "%v", err)
	}
	rr, rw, err := os.Pipe()
	if err != nil {
		jr.Close()
		jw.Close()
		return nil, nil, fail("internal", "%v", err)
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
			return nil, nil, fail("internal", "%v", err)
		}
		defer f.Close()
		cmd.Stdout = f
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{
			Uid:    uint32(a.UID),
			Gid:    uint32(a.UID),
			Groups: workerGroups(a, j.Req.Op, j.Req.Parts, j.Req.Part),
		},
		Pdeathsig: syscall.SIGKILL,
	}
	err = cmd.Start()
	jr.Close()
	rw.Close()
	if err != nil {
		jw.Close()
		rr.Close()
		return nil, nil, fail("internal", "worker: %v", err)
	}
	_ = json.NewEncoder(jw).Encode(j)
	jw.Close()
	b, _ := io.ReadAll(io.LimitReader(rr, maxKeystoreBytes+maxQueryBytes+1<<20))
	rr.Close()
	werr := cmd.Wait()
	var o outcome
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, nil, fail("internal", "worker ended without a result: %v", werr)
	}
	if o.Error != nil {
		return nil, nil, o.Error
	}
	return o.Result, o.Keystore, nil
}

func worker() {
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		os.Exit(1)
	}
	jf := os.NewFile(3, "job")
	rf := os.NewFile(4, "result")
	var j job
	var o outcome
	if err := json.NewDecoder(io.LimitReader(jf, maxKeystoreBytes+maxRequest+4096)).Decode(&j); err != nil {
		o.Error = fail("internal", "job: %v", err)
	} else {
		res, ks, f := runJob(context.Background(), j, deviceLayout.forUser(j.Req.User), os.Stdin, os.Stdout)
		o.Error = f
		o.Keystore = ks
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
	var args []string
	for _, p := range parts {
		if r := l.root(p, pkg); r != "" {
			args = append(args, r)
		}
	}
	if len(args) == 0 {
		return
	}
	cmdArgs := append([]string{"-R", "-F"}, args...)
	if err := exec.Command("/system/bin/restorecon", cmdArgs...).Run(); err != nil {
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

type mcsWake struct {
	User    int    `json:"user"`
	Package string `json:"package"`
}

type mcsWorkerJob struct {
	User int    `json:"user"`
	Addr string `json:"addr"`
}

type mcsWatcher struct {
	cancel context.CancelFunc
}

type mcsHub struct {
	self     string
	packages string
	mu       sync.Mutex
	watchers map[int]*mcsWatcher
	subs     map[chan mcsWake]struct{}
}

func newMCSHub(self, packages string) *mcsHub {
	return &mcsHub{
		self:     self,
		packages: packages,
		watchers: make(map[int]*mcsWatcher),
		subs:     make(map[chan mcsWake]struct{}),
	}
}

func (h *mcsHub) subscribe() chan mcsWake {
	ch := make(chan mcsWake, 32)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *mcsHub) unsubscribe(ch chan mcsWake) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

func (h *mcsHub) emit(w mcsWake) {
	h.mu.Lock()
	for ch := range h.subs {
		select {
		case ch <- w:
		default:
		}
	}
	h.mu.Unlock()
}

func (h *mcsHub) setStandby(user int, watch bool) (bool, *failure) {
	if !watch {
		h.mu.Lock()
		if w, ok := h.watchers[user]; ok {
			w.cancel()
			delete(h.watchers, user)
		}
		h.mu.Unlock()
		return false, nil
	}
	list, _ := readCapped(h.packages, maxPackagesList)
	a, err := lookup(list, gmsPackage)
	if err != nil {
		return false, nil
	}
	target := a.forUser(user)

	h.mu.Lock()
	if prev, ok := h.watchers[user]; ok {
		prev.cancel()
		delete(h.watchers, user)
	}
	if len(h.watchers) >= maxMCSWatchers {
		h.mu.Unlock()
		return false, fail("busy", "too many mcs watchers")
	}
	ctx, cancel := context.WithCancel(context.Background())
	entry := &mcsWatcher{cancel: cancel}
	h.watchers[user] = entry
	h.mu.Unlock()

	go h.supervise(ctx, entry, user, target)
	return true, nil
}

func (h *mcsHub) supervise(ctx context.Context, entry *mcsWatcher, user int, target app) {
	defer func() {
		h.mu.Lock()
		if h.watchers[user] == entry {
			delete(h.watchers, user)
		}
		h.mu.Unlock()
	}()
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		started := time.Now()
		wake, stop, err := h.runOnce(ctx, user, target)
		if err == nil && wake.Package != "" {
			h.emit(wake)
			return
		}
		if stop || ctx.Err() != nil {
			return
		}
		if time.Since(started) > time.Minute {
			backoff = 5 * time.Second
		}
		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		backoff = min(backoff*2, 120*time.Second)
	}
}

func (h *mcsHub) runOnce(ctx context.Context, user int, target app) (mcsWake, bool, error) {
	jr, jw, err := os.Pipe()
	if err != nil {
		return mcsWake{}, false, err
	}
	rr, rw, err := os.Pipe()
	if err != nil {
		jr.Close()
		jw.Close()
		return mcsWake{}, false, err
	}
	cmd := exec.CommandContext(ctx, h.self, "mcs-worker")
	cmd.ExtraFiles = []*os.File{jr, rw}
	cmd.Stderr = os.Stderr
	cmd.Env = append(childEnv(), "SSL_CERT_DIR=/apex/com.android.conscrypt/cacerts:/system/etc/security/cacerts")
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{
			Uid:    uint32(target.UID),
			Gid:    uint32(target.UID),
			Groups: []uint32{uint32(target.cacheGID()), aidInet},
		},
		Pdeathsig: syscall.SIGKILL,
	}
	if err := cmd.Start(); err != nil {
		jr.Close()
		jw.Close()
		rr.Close()
		rw.Close()
		return mcsWake{}, false, err
	}
	jr.Close()
	rw.Close()
	_ = json.NewEncoder(jw).Encode(mcsWorkerJob{User: user, Addr: mcsAddr})
	jw.Close()
	b, _ := io.ReadAll(io.LimitReader(rr, 4096))
	rr.Close()
	werr := cmd.Wait()
	if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == mcsExitNoCreds {
		return mcsWake{}, true, werr
	}
	if werr != nil {
		return mcsWake{}, false, werr
	}
	var wake mcsWake
	if err := json.Unmarshal(b, &wake); err != nil || wake.User <= 0 || wake.Package == "" {
		return mcsWake{}, false, errors.New("invalid mcs wake")
	}
	return wake, false, nil
}

func (s *session) mcsStandby(user int, watch bool) {
	watching, f := s.hub.setStandby(user, watch)
	if f != nil {
		s.failed(f)
		return
	}
	_ = s.reply(ok(map[string]any{"watching": watching}))
}

func (s *session) mcsEvents() {
	if s.reply(ok(nil)) != nil {
		return
	}
	ch := s.hub.subscribe()
	defer s.hub.unsubscribe(ch)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_, _ = io.Copy(io.Discard, s.in)
		cancel()
	}()

	enc := json.NewEncoder(s.conn)
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-ch:
			_ = s.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
			if enc.Encode(map[string]any{"ok": true, "user": ev.User, "package": ev.Package}) != nil {
				return
			}
		}
	}
}

func mcsWorker() {
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		os.Exit(1)
	}
	jf := os.NewFile(3, "job")
	rf := os.NewFile(4, "result")
	var j mcsWorkerJob
	if err := json.NewDecoder(io.LimitReader(jf, 4096)).Decode(&j); err != nil || j.User <= 0 || j.Addr == "" {
		os.Exit(mcsExitNoCreds)
	}
	raw, err := readFileNoFollow(deviceLayout.forUser(j.User).root("data", gmsPackage), "files", "popcan_mcs.json")
	if err != nil {
		os.Exit(mcsExitNoCreds)
	}
	creds, aid, err := parseMCSCreds(raw)
	if err != nil {
		os.Exit(mcsExitNoCreds)
	}
	d := &net.Dialer{Timeout: 20 * time.Second}
	conn, err := tls.DialWithDialer(d, "tcp", j.Addr, &tls.Config{
		ServerName: "mtalk.google.com",
		MinVersion: tls.VersionTLS12,
	})
	if err != nil {
		os.Exit(1)
	}
	pkg, authFailed, err := watchMCSSession(context.Background(), conn, creds, aid, mcsDefaultPingInterval)
	if authFailed {
		os.Exit(mcsExitNoCreds)
	}
	if err != nil || pkg == "" {
		os.Exit(1)
	}
	_ = json.NewEncoder(rf).Encode(mcsWake{User: j.User, Package: pkg})
	_ = rf.Close()
}

func readFileNoFollow(root string, parts ...string) ([]byte, error) {
	if len(parts) == 0 {
		return nil, os.ErrInvalid
	}
	fd, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|nofollow, 0)
	if err != nil {
		return nil, err
	}
	for _, dir := range parts[:len(parts)-1] {
		next, err := unix.Openat(fd, dir, unix.O_RDONLY|unix.O_DIRECTORY|nofollow, 0)
		_ = unix.Close(fd)
		if err != nil {
			return nil, err
		}
		fd = next
	}
	fileFD, err := unix.Openat(fd, parts[len(parts)-1], unix.O_RDONLY|nofollow, 0)
	_ = unix.Close(fd)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fileFD), parts[len(parts)-1])
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, mcsMaxCredBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > mcsMaxCredBytes {
		return nil, os.ErrInvalid
	}
	return b, nil
}
