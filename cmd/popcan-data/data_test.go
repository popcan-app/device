package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func testLayout(t *testing.T) layout {
	d := t.TempDir()
	l := layout{Data: d + "/data", DE: d + "/de", External: d + "/ext", Obb: d + "/obb"}
	for _, p := range allParts {
		if r := l.root(p, "com.example.app"); r != "" {
			if err := os.MkdirAll(r, 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	return l
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o640); err != nil {
		t.Fatal(err)
	}
}

func testOwner() owner { return owner{gid: func(int) int { return os.Getgid() }} }

func TestExportImportRoundTrip(t *testing.T) {
	src, dst := testLayout(t), testLayout(t)
	pkg := "com.example.app"
	write(t, src.root("data", pkg)+"/shared_prefs/a.xml", "<map/>")
	write(t, src.root("data", pkg)+"/files/deep/b.bin", strings.Repeat("x", 70000))
	write(t, src.root("data", pkg)+"/cache/skip", "cached")
	write(t, src.root("user_de", pkg)+"/c.txt", "de")
	if err := os.Symlink("files/deep", src.root("data", pkg)+"/link"); err != nil {
		t.Fatal(err)
	}
	write(t, dst.root("data", pkg)+"/stale", "old")
	var buf bytes.Buffer
	st, err := exportTar(&buf, src, pkg, []string{"data", "user_de"}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Bytes != 6+70000+2 {
		t.Fatalf("exported %d bytes", st.Bytes)
	}
	if _, _, err := importTar(bytes.NewReader(buf.Bytes()), dst, pkg, []string{"data", "user_de"}, testOwner()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dst.root("data", pkg) + "/files/deep/b.bin")
	if err != nil || len(b) != 70000 {
		t.Fatalf("b.bin: %v %d", err, len(b))
	}
	if _, err := os.Stat(dst.root("data", pkg) + "/stale"); !os.IsNotExist(err) {
		t.Fatal("stale file survived the restore")
	}
	if _, err := os.Stat(dst.root("data", pkg) + "/cache/skip"); !os.IsNotExist(err) {
		t.Fatal("cache content was exported")
	}
	if fi, err := os.Stat(dst.root("data", pkg) + "/cache"); err != nil || !fi.IsDir() {
		t.Fatal("cache directory missing")
	}
	if l, err := os.Readlink(dst.root("data", pkg) + "/link"); err != nil || l != "files/deep" {
		t.Fatalf("link: %q %v", l, err)
	}
	if fi, _ := os.Stat(dst.root("data", pkg) + "/shared_prefs/a.xml"); fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", fi.Mode())
	}
}

func tarOf(t *testing.T, entries ...*tar.Header) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range entries {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			tw.Write(bytes.Repeat([]byte("a"), int(h.Size)))
		}
	}
	tw.Close()
	return buf.Bytes()
}

func TestImportRefusesEscapes(t *testing.T) {
	pkg := "com.example.app"
	outside := t.TempDir()
	cases := map[string][]*tar.Header{
		"dotdot":   {{Name: "data/../../x", Typeflag: tar.TypeReg, Size: 1, Mode: 0o600}},
		"absolute": {{Name: "/etc/x", Typeflag: tar.TypeReg, Size: 1, Mode: 0o600}},
		"part":     {{Name: "external/x", Typeflag: tar.TypeReg, Size: 1, Mode: 0o600}},
		"through symlink": {
			{Name: "data/l", Typeflag: tar.TypeSymlink, Linkname: outside, Mode: 0o777},
			{Name: "data/l/pwned", Typeflag: tar.TypeReg, Size: 1, Mode: 0o600},
		},
		"over symlink dir": {
			{Name: "data/l", Typeflag: tar.TypeSymlink, Linkname: outside, Mode: 0o777},
			{Name: "data/l/sub/", Typeflag: tar.TypeDir, Mode: 0o700},
		},
	}
	for name, hs := range cases {
		t.Run(name, func(t *testing.T) {
			l := testLayout(t)
			_, _, err := importTar(bytes.NewReader(tarOf(t, hs...)), l, pkg, []string{"data", "user_de"}, testOwner())
			if err == nil {
				t.Fatal("accepted")
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Fatal("wrote outside the app's directory")
			}
		})
	}
}

func TestImportReplacesSymlinkFile(t *testing.T) {
	pkg := "com.example.app"
	l := testLayout(t)
	outside := t.TempDir() + "/victim"
	write(t, outside, "keep")
	hs := []*tar.Header{
		{Name: "data/f", Typeflag: tar.TypeSymlink, Linkname: outside, Mode: 0o777},
		{Name: "data/f", Typeflag: tar.TypeReg, Size: 3, Mode: 0o600},
	}
	if _, _, err := importTar(bytes.NewReader(tarOf(t, hs...)), l, pkg, []string{"data"}, testOwner()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(outside); string(b) != "keep" {
		t.Fatal("followed a symlink while writing")
	}
}

func TestExportDoesNotFollowSymlinks(t *testing.T) {
	pkg := "com.example.app"
	l := testLayout(t)
	secret := t.TempDir()
	write(t, secret+"/s", "secret")
	os.Symlink(secret, l.root("data", pkg)+"/out")
	var buf bytes.Buffer
	if _, err := exportTar(&buf, l, pkg, []string{"data"}, true, nil); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(buf.Bytes(), []byte("secret")) {
		t.Fatal("exported a file through a symlink")
	}
}

func TestGIDMapping(t *testing.T) {
	o := app{UID: 10123}.owner()
	for in, want := range map[int]int{10007: 10123, 20007: 20123, 1078: 1078, 1079: 1079, 0: 10123, 1000: 10123} {
		if got := o.gid(in); got != want {
			t.Errorf("gid %d -> %d, want %d", in, got, want)
		}
	}
}

func TestLookup(t *testing.T) {
	list := []byte("app.popcan.device 10026 0 /data/user/0/app.popcan.device platform:privapp none\ncom.example.app 10123 0 /data/user/0/com.example.app default:targetSdkVersion=34 3003\nandroid 1000 0 /data/system platform none\n")
	if a, err := lookup(list, "com.example.app"); err != nil || a.UID != 10123 {
		t.Fatal(a, err)
	}
	if _, err := lookup(list, "android"); err == nil {
		t.Fatal("accepted a system uid")
	}
	if _, err := lookup(list, "../etc"); err == nil {
		t.Fatal("accepted a path")
	}
	if _, err := lookup(list, "com.example.none"); err != errNotInstalled {
		t.Fatal(err)
	}
	if !allowedPeer(10026, list) || !allowedPeer(0, list) || allowedPeer(10123, list) || allowedPeer(2000, list) {
		t.Fatal("peer rule")
	}
}

func entryBytes(prio byte, tag, msg string, sec, nsec, lid, uid uint32, pid int32) []byte {
	payload := append(append(append([]byte{prio}, tag...), 0), msg+"\x00"...)
	b := make([]byte, 28)
	binary.LittleEndian.PutUint16(b[0:], uint16(len(payload)))
	binary.LittleEndian.PutUint16(b[2:], 28)
	binary.LittleEndian.PutUint32(b[4:], uint32(pid))
	binary.LittleEndian.PutUint32(b[8:], 7)
	binary.LittleEndian.PutUint32(b[12:], sec)
	binary.LittleEndian.PutUint32(b[16:], nsec)
	binary.LittleEndian.PutUint32(b[20:], lid)
	binary.LittleEndian.PutUint32(b[24:], uid)
	return append(b, payload...)
}

func TestLogEntries(t *testing.T) {
	var stream []byte
	stream = append(stream, entryBytes(4, "Probe", "hello", 1700000000, 5e8, 0, 10123, 42)...)
	stream = append(stream, entryBytes(3, "Probe", "debug", 1700000001, 0, 0, 10123, 42)...)
	stream = append(stream, entryBytes(6, "Other", "boom\n", 1700000002, 0, 4, 10124, 43)...)
	e, err := readEntry(bufio.NewReader(bytes.NewReader(stream)))
	if err != nil || e.Time != 1700000000500 || e.Level != "I" || e.Tag != "Probe" || e.Message != "hello" || e.UID != 10123 || e.PID != 42 || e.Buffer != "main" {
		t.Fatalf("%+v %v", e, err)
	}
	q := logQuery{Level: "I"}
	q.validate()
	got, trunc, err := collect(bytes.NewReader(stream), q)
	if err != nil || len(got) != 2 || trunc || got[1].Buffer != "crash" || got[1].Message != "boom" {
		t.Fatalf("%+v %v %v", got, trunc, err)
	}
	q = logQuery{Max: 1, UIDs: []int{10123}}
	q.validate()
	got, trunc, _ = collect(bytes.NewReader(stream), q)
	if len(got) != 1 || !trunc || got[0].Message != "debug" {
		t.Fatalf("%+v %v", got, trunc)
	}
}

func TestLogcatArgs(t *testing.T) {
	q := logQuery{UIDs: []int{10123}, Since: 1700000000123}
	if err := q.validate(); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(logcatArgs(q, time.Unix(0, 0)), " ")
	if got != "-B -b main,system,crash -d -T 1700000000.123 --uid=10123" {
		t.Fatal(got)
	}
	q = logQuery{Follow: true, Tail: 50}
	q.validate()
	if got := strings.Join(logcatArgs(q, time.Unix(0, 0)), " "); got != "-B -b main,system,crash -T 50" {
		t.Fatal(got)
	}
	for _, bad := range []logQuery{{Level: "X"}, {Buffers: []string{"events"}}, {Tags: []string{""}}, {UIDs: make([]int, 65)}} {
		if bad.validate() == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestParseRows(t *testing.T) {
	out := "[{\"id\":1,\"name\":\"a\\nb\",\"v\":null},\n{\"id\":2,\"name\":\"c\",\"v\":1.5}]\n"
	r, err := parseRows(strings.NewReader(out), 10, 1<<20)
	if err != nil || !slices.Equal(r.Columns, []string{"id", "name", "v"}) || len(r.Rows) != 2 || r.Rows[0][1] != "a\nb" || r.Truncated {
		t.Fatalf("%+v %v", r, err)
	}
	r, _ = parseRows(strings.NewReader(out), 1, 1<<20)
	if len(r.Rows) != 1 || !r.Truncated {
		t.Fatalf("%+v", r)
	}
	r, _ = parseRows(strings.NewReader(out), 10, 20)
	if !r.Truncated {
		t.Fatal("byte cap")
	}
}

func TestDecodeRequest(t *testing.T) {
	for _, bad := range []string{
		`{"op":"query","package":"com.example.app","db":"x.db","sql":".shell id"}`,
		`{"op":"query","package":"com.example.app","db":"../x.db","sql":"select 1"}`,
		`{"op":"import","package":"com.example.app"}`,
		`{"op":"export","package":"com.example.app","parts":["system"]}`,
		`{"op":"export","package":"app.popcan.device"}`,
		`{"op":"shell"}`,
		`{"op":"images","package":"com.example.app","since":-1}`,
		`{"op":"image","package":"com.example.app","path":"data/databases/x.db"}`,
		`{"op":"image","package":"com.example.app","path":"data/cache/../shared_prefs/a.xml"}`,
		`{"op":"image","package":"com.example.app","path":"data/cache/a","offset":9000}`,
		`{"op":"images","package":"app.popcan.device"}`,
		`{"op":"export","package":"com.example.app","user":1000}`,
		`{"op":"clone","package":"com.example.app","user":0,"toUser":0}`,
		`{"op":"clone","package":"com.example.app","user":2,"toUser":2}`,
		`{"op":"list","package":"com.example.app","part":"keystore"}`,
		`{"op":"stat","package":"com.example.app"}`,
		`{"op":"move","package":"com.example.app","from":"/a"}`,
		`{"op":"write","package":"com.example.app","path":"/a"}`,
		`nope`,
	} {
		if _, f := decodeRequest([]byte(bad)); f == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	r, f := decodeRequest([]byte(`{"op":"export","package":"com.example.app","user":256,"parts":["obb","data"]}`))
	if f != nil || r.User != 256 || !slices.Equal(r.Parts, []string{"data", "obb"}) {
		t.Fatal(r.User, r.Parts, f)
	}
	r, f = decodeRequest([]byte(`{"op":"image","package":"com.example.app","path":"data/cache/img/a.0","offset":12}`))
	if f != nil || r.Path != "data/cache/img/a.0" || r.Offset != 12 {
		t.Fatal(r.imageRequest, f)
	}
	r, f = decodeRequest([]byte(`{"op":"images","package":"com.example.app","since":1700000000000,"max":100}`))
	if f != nil || r.Since != 1700000000000 || r.Max != 100 {
		t.Fatal(r.logQuery, f)
	}
	r, f = decodeRequest([]byte(`{"op":"clone","package":"com.example.app","user":0,"toUser":10}`))
	if f != nil || r.User != 0 || r.ToUser != 10 || !slices.Equal(r.Parts, []string{"data", "user_de", "keystore"}) {
		t.Fatal(r, f)
	}
}

func TestUserLayoutAndClone(t *testing.T) {
	l := deviceLayout.forUser(10)
	if l.Data != "/data/user/10" || l.DE != "/data/user_de/10" ||
		l.External != "/data/media/10/Android/data" || l.Obb != "/data/media/10/Android/obb" {
		t.Fatalf("forUser(10): %+v", l)
	}
	a := app{Package: "com.example.app", UID: 10075}.forUser(10)
	if a.UID != 1010075 || a.cacheGID() != 1020075 {
		t.Fatalf("forUser uid/gid: %+v %d", a, a.cacheGID())
	}
	src, dst := testLayout(t), testLayout(t)
	pkg := "com.example.app"
	write(t, src.root("data", pkg)+"/files/token.txt", "abc")
	write(t, src.root("data", pkg)+"/cache/tmp.bin", "cached")
	st, fail := cloneData(src, dst, pkg, []string{"data", "user_de"}, false, testOwner())
	if fail != nil || st.Bytes != 3 {
		t.Fatalf("cloneData: %+v %v", st, fail)
	}
	got, err := os.ReadFile(dst.root("data", pkg) + "/files/token.txt")
	if err != nil || string(got) != "abc" {
		t.Fatalf("cloned file: %q %v", got, err)
	}
	if _, err := os.Stat(dst.root("data", pkg) + "/cache/tmp.bin"); !os.IsNotExist(err) {
		t.Fatal("cache copied without cache=true")
	}
}

func TestFindDatabases(t *testing.T) {
	pkg := "com.example.app"
	l := testLayout(t)
	write(t, l.root("data", pkg)+"/databases/app.db", "SQLite format 3\x00rest")
	write(t, l.root("data", pkg)+"/databases/app.db-wal", "x")
	write(t, l.root("data", pkg)+"/files/notdb", "hello world, longer")
	write(t, l.root("user_de", pkg)+"/x.sqlite", "SQLite format 3\x00rest")
	dbs, err := findDatabases(l, pkg)
	if err != nil || len(dbs) != 2 || dbs[0].Path != "data/databases/app.db" || !dbs[0].WAL || dbs[1].Path != "user_de/x.sqlite" {
		t.Fatalf("%+v %v", dbs, err)
	}
	if p, err := dbPath(l, pkg, "app.db"); err != nil || p != l.root("data", pkg)+"/databases/app.db" {
		t.Fatal(p, err)
	}
}

func TestImmutableURI(t *testing.T) {
	got := immutableURI("/data/user/0/a.b/app_chrome/Default/Account Web Data#1?x")
	want := "file:/data/user/0/a.b/app_chrome/Default/Account%20Web%20Data%231%3Fx?immutable=1"
	if got != want {
		t.Fatalf("got %s", got)
	}
}

func TestSQLNeverAnOption(t *testing.T) {
	args := sqliteArgs("/data/user/0/a/databases/x.db", "-cmd .shell id")
	if last := args[len(args)-1]; strings.HasPrefix(last, "-") || strings.HasPrefix(last, ".") {
		t.Fatalf("SQL argument %q would be read as an option or a dot command", last)
	}
}

func TestWorkerGroups(t *testing.T) {
	a := app{Package: "com.example", UID: 10075}
	for _, tt := range []struct {
		op    string
		parts []string
		part  string
		want  []uint32
	}{
		{"query", nil, "", []uint32{20075}},
		{"databases", nil, "", []uint32{20075}},
		{"images", nil, "", []uint32{20075}},
		{"image", nil, "", []uint32{20075}},
		{"export", []string{"data", "user_de"}, "", []uint32{20075}},
		{"import", []string{"data", "external"}, "", []uint32{20075, mediaRW, extDataRW, extObbRW, everybody}},
		{"clone_import", []string{"obb"}, "", []uint32{20075, mediaRW, extDataRW, extObbRW, everybody}},
		{"export", []string{"obb"}, "", []uint32{20075, mediaRW, extDataRW, extObbRW, everybody}},
		{"list", nil, "data", []uint32{20075}},
		{"write", nil, "external", []uint32{20075, mediaRW, extDataRW, extObbRW, everybody}},
		{"read", nil, "obb", []uint32{20075, mediaRW, extDataRW, extObbRW, everybody}},
	} {
		if got := workerGroups(a, tt.op, tt.parts, tt.part); !slices.Equal(got, tt.want) {
			t.Errorf("%s %v %q: %v, want %v", tt.op, tt.parts, tt.part, got, tt.want)
		}
	}
}

func TestFreezeRequestAndUID(t *testing.T) {
	req, f := decodeRequest([]byte(`{"op":"freeze","package":"com.example.app","user":10,"frozen":true}`))
	if f != nil || req.Op != "freeze" || req.User != 10 || !req.Frozen {
		t.Fatalf("decode freeze: %+v %v", req, f)
	}
	cg := t.TempDir()
	pids, f := freezeUID(cg, 10065, true)
	if f != nil || len(pids) != 0 {
		t.Fatalf("missing uid dir: %v %v", pids, f)
	}
	live := filepath.Join(cg, "apps", "uid_10065", "pid_1234")
	dead := filepath.Join(cg, "apps", "uid_10065", "pid_999")
	other := filepath.Join(cg, "uid_10065", "pid_2000")
	write(t, filepath.Join(live, "cgroup.procs"), "1234\n")
	write(t, filepath.Join(live, "cgroup.freeze"), "0\n")
	write(t, filepath.Join(dead, "cgroup.procs"), "")
	write(t, filepath.Join(dead, "cgroup.freeze"), "0\n")
	write(t, filepath.Join(other, "cgroup.procs"), "2000\n")
	write(t, filepath.Join(other, "cgroup.freeze"), "0\n")

	pids, f = freezeUID(cg, 10065, true)
	if f != nil || !slices.Equal(pids, []int{1234, 2000}) {
		t.Fatalf("freeze: %v %v", pids, f)
	}
	if b, _ := os.ReadFile(filepath.Join(live, "cgroup.freeze")); string(b) != "1\n" {
		t.Fatalf("live cgroup.freeze = %q, want 1", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dead, "cgroup.freeze")); string(b) != "0\n" {
		t.Fatalf("dead cgroup.freeze = %q, want untouched", b)
	}
	pids, f = freezeUID(cg, 10065, false)
	if f != nil || !slices.Equal(pids, []int{1234, 2000}) {
		t.Fatalf("unfreeze: %v %v", pids, f)
	}
	if b, _ := os.ReadFile(filepath.Join(live, "cgroup.freeze")); string(b) != "0\n" {
		t.Fatalf("live cgroup.freeze after unfreeze = %q, want 0", b)
	}
}
