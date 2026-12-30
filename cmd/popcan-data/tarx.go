package main

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	maxDepth   = 64
	maxName    = 4096
	maxEntries = 500000
)

var allParts = []string{"data", "user_de", "external", "obb", "keystore"}

type layout struct {
	Data, DE, External, Obb string
}

var deviceLayout = layout{
	Data:     "/data/user/0",
	DE:       "/data/user_de/0",
	External: "/data/media/0/Android/data",
	Obb:      "/data/media/0/Android/obb",
}

func (l layout) forUser(u int) layout {
	if u <= 0 {
		return l
	}
	suf := "/" + strconv.Itoa(u)
	return layout{
		Data:     strings.TrimSuffix(l.Data, "/0") + suf,
		DE:       strings.TrimSuffix(l.DE, "/0") + suf,
		External: strings.TrimSuffix(l.External, "/0/Android/data") + suf + "/Android/data",
		Obb:      strings.TrimSuffix(l.Obb, "/0/Android/obb") + suf + "/Android/obb",
	}
}

func (l layout) root(part, pkg string) string {
	switch part {
	case "data":
		return l.Data + "/" + pkg
	case "user_de":
		return l.DE + "/" + pkg
	case "external":
		return l.External + "/" + pkg
	case "obb":
		return l.Obb + "/" + pkg
	}
	return ""
}

func parseParts(in []string) ([]string, error) {
	if len(in) == 0 {
		return []string{"data", "user_de", "keystore"}, nil
	}
	var out []string
	for _, p := range in {
		if !slices.Contains(allParts, p) {
			return nil, fmt.Errorf("unknown part %q", p)
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return slices.Index(allParts, a) - slices.Index(allParts, b) })
	return out, nil
}

type stats struct {
	Entries int   `json:"entries"`
	Bytes   int64 `json:"bytes"`
	Skipped int   `json:"skipped"`
}

func openDir(dirfd int, name string) (int, error) {
	return unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
}

func readNames(dirfd int) ([]string, error) {
	d, err := unix.Dup(dirfd)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(d), "dir")
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	return names, nil
}

func isCacheDir(rel string) bool {
	return rel == "cache" || rel == "code_cache"
}

func exportTar(w io.Writer, l layout, pkg string, parts []string, cache bool, keystore []byte) (stats, error) {
	tw := tar.NewWriter(w)
	var st stats
	for _, p := range parts {
		if p == "keystore" {
			if len(keystore) > 0 {
				if err := writeKeystoreTar(tw, keystore, &st); err != nil {
					return st, err
				}
			}
			continue
		}
		fd, err := unix.Open(l.root(p, pkg), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if errors.Is(err, unix.ENOENT) {
			continue
		}
		if err != nil {
			return st, fmt.Errorf("%s: %w", p, err)
		}
		var s unix.Stat_t
		err = unix.Fstat(fd, &s)
		if err == nil {
			err = writeHeader(tw, p+"/", &s, "", fd, &st)
		}
		if err == nil {
			err = walkExport(tw, fd, p, "", cache, 0, &st)
		}
		unix.Close(fd)
		if err != nil {
			return st, err
		}
	}
	return st, tw.Close()
}

func writeHeader(tw *tar.Writer, name string, s *unix.Stat_t, link string, fd int, st *stats) error {
	h := &tar.Header{
		Name:    name,
		Mode:    int64(uint32(s.Mode) & 0o7777),
		Uid:     int(s.Uid),
		Gid:     int(s.Gid),
		ModTime: mtime(s),
		Format:  tar.FormatPAX,
	}
	switch uint32(s.Mode) & unix.S_IFMT {
	case unix.S_IFDIR:
		h.Typeflag = tar.TypeDir
	case unix.S_IFREG:
		h.Typeflag = tar.TypeReg
		h.Size = s.Size
	case unix.S_IFLNK:
		h.Typeflag = tar.TypeSymlink
		h.Linkname = link
	}
	if fd >= 0 {
		if label := fileLabel(fd); label != "" {
			h.PAXRecords = map[string]string{"SCHILY.xattr.security.selinux": label}
		}
	}
	st.Entries++
	if st.Entries > maxEntries {
		return errors.New("too many entries")
	}
	return tw.WriteHeader(h)
}

func walkExport(tw *tar.Writer, dirfd int, part, rel string, cache bool, depth int, st *stats) error {
	if depth >= maxDepth {
		return errors.New("directory tree too deep")
	}
	names, err := readNames(dirfd)
	if err != nil {
		return err
	}
	for _, name := range names {
		child := path.Join(rel, name)
		var s unix.Stat_t
		if err := unix.Fstatat(dirfd, name, &s, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			if errors.Is(err, unix.ENOENT) {
				continue
			}
			return err
		}
		switch uint32(s.Mode) & unix.S_IFMT {
		case unix.S_IFDIR:
			cfd, err := openDir(dirfd, name)
			if err != nil {
				return fmt.Errorf("%s: %w", child, err)
			}
			err = unix.Fstat(cfd, &s)
			if err == nil {
				err = writeHeader(tw, part+"/"+child+"/", &s, "", cfd, st)
			}
			if err == nil && (cache || depth > 0 || !isCacheDir(name)) {
				err = walkExport(tw, cfd, part, child, cache, depth+1, st)
			}
			unix.Close(cfd)
			if err != nil {
				return err
			}
		case unix.S_IFREG:
			if err := exportFile(tw, dirfd, name, part+"/"+child, st); err != nil {
				return err
			}
		case unix.S_IFLNK:
			buf := make([]byte, maxName)
			n, err := unix.Readlinkat(dirfd, name, buf)
			if err != nil {
				return err
			}
			if err := writeHeader(tw, part+"/"+child, &s, string(buf[:n]), -1, st); err != nil {
				return err
			}
		default:
			st.Skipped++
		}
	}
	return nil
}

func exportFile(tw *tar.Writer, dirfd int, name, full string, st *stats) error {
	fd, err := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", full, err)
	}
	f := os.NewFile(uintptr(fd), full)
	defer f.Close()
	var s unix.Stat_t
	if err := unix.Fstat(fd, &s); err != nil {
		return err
	}
	if uint32(s.Mode)&unix.S_IFMT != unix.S_IFREG {
		st.Skipped++
		return nil
	}
	if err := writeHeader(tw, full, &s, "", fd, st); err != nil {
		return err
	}
	once := readOnce(f)
	defer once.drop()
	n, err := io.Copy(tw, io.LimitReader(once, s.Size))
	if err != nil {
		return err
	}
	if n < s.Size {
		if _, err := io.CopyN(tw, zeros{}, s.Size-n); err != nil {
			return err
		}
	}
	st.Bytes += s.Size
	return nil
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func splitName(name string, parts []string) (string, []string, error) {
	if name == "" || len(name) > maxName || strings.ContainsRune(name, 0) || strings.HasPrefix(name, "/") {
		return "", nil, fmt.Errorf("invalid entry name %q", name)
	}
	segs := strings.Split(strings.TrimSuffix(name, "/"), "/")
	for _, s := range segs {
		if s == "" || s == "." || s == ".." {
			return "", nil, fmt.Errorf("invalid entry name %q", name)
		}
	}
	if !slices.Contains(parts, segs[0]) {
		return "", nil, fmt.Errorf("entry %q is outside the parts being restored", name)
	}
	if len(segs)-1 > maxDepth {
		return "", nil, errors.New("entry too deep")
	}
	return segs[0], segs[1:], nil
}

type owner struct {
	gid func(int) int
}

func (a app) owner() owner {
	return owner{gid: func(g int) int {
		switch {
		case g >= 20000 && g <= 29999:
			return a.cacheGID()
		case g == extDataRW || g == extObbRW:
			return g
		default:
			return a.UID
		}
	}}
}

func wipe(dirfd int, depth int) error {
	if depth >= maxDepth {
		return errors.New("directory tree too deep")
	}
	names, err := readNames(dirfd)
	if err != nil {
		return err
	}
	for _, name := range names {
		var s unix.Stat_t
		if err := unix.Fstatat(dirfd, name, &s, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			if errors.Is(err, unix.ENOENT) {
				continue
			}
			return err
		}
		if uint32(s.Mode)&unix.S_IFMT == unix.S_IFDIR {
			cfd, err := openDir(dirfd, name)
			if err != nil {
				return err
			}
			err = wipe(cfd, depth+1)
			unix.Close(cfd)
			if err != nil {
				return err
			}
			if err := unix.Unlinkat(dirfd, name, unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
				return err
			}
			continue
		}
		if err := unix.Unlinkat(dirfd, name, 0); err != nil && !errors.Is(err, unix.ENOENT) {
			return err
		}
	}
	return nil
}

func removeEntry(dirfd int, name string) error {
	var s unix.Stat_t
	if err := unix.Fstatat(dirfd, name, &s, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return err
	}
	if uint32(s.Mode)&unix.S_IFMT == unix.S_IFDIR {
		cfd, err := openDir(dirfd, name)
		if err != nil {
			return err
		}
		err = wipe(cfd, 0)
		unix.Close(cfd)
		if err != nil {
			return err
		}
		return unix.Unlinkat(dirfd, name, unix.AT_REMOVEDIR)
	}
	return unix.Unlinkat(dirfd, name, 0)
}

func parentDir(root int, segs []string) (int, error) {
	fd, err := unix.Dup(root)
	if err != nil {
		return -1, err
	}
	for _, s := range segs {
		next, err := openDir(fd, s)
		if errors.Is(err, unix.ENOENT) {
			if err := unix.Mkdirat(fd, s, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
				unix.Close(fd)
				return -1, err
			}
			next, err = openDir(fd, s)
		}
		unix.Close(fd)
		if err != nil {
			return -1, fmt.Errorf("%s: %w", s, err)
		}
		fd = next
	}
	return fd, nil
}

func writeKeystoreTar(tw *tar.Writer, data []byte, st *stats) error {
	now := time.Now().UTC()
	st.Entries++
	if st.Entries > maxEntries {
		return errors.New("too many entries")
	}
	if err := tw.WriteHeader(&tar.Header{
		Name:     "keystore/",
		Mode:     0o700,
		ModTime:  now,
		Typeflag: tar.TypeDir,
		Format:   tar.FormatPAX,
	}); err != nil {
		return err
	}
	st.Entries++
	if st.Entries > maxEntries {
		return errors.New("too many entries")
	}
	if err := tw.WriteHeader(&tar.Header{
		Name:     "keystore/keys.json",
		Mode:     0o600,
		Size:     int64(len(data)),
		ModTime:  now,
		Typeflag: tar.TypeReg,
		Format:   tar.FormatPAX,
	}); err != nil {
		return err
	}
	n, err := tw.Write(data)
	st.Bytes += int64(n)
	return err
}

func importTar(r io.Reader, l layout, pkg string, parts []string, own owner) (stats, []byte, error) {
	var st stats
	var ks []byte
	roots := map[string]int{}
	defer func() {
		for _, fd := range roots {
			unix.Close(fd)
		}
	}()
	for _, p := range parts {
		if p == "keystore" {
			continue
		}
		fd, err := unix.Open(l.root(p, pkg), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return st, nil, fmt.Errorf("%s: %w", p, err)
		}
		roots[p] = fd
		if err := wipe(fd, 0); err != nil {
			return st, nil, fmt.Errorf("%s: %w", p, err)
		}
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return st, ks, nil
		}
		if err != nil {
			return st, nil, err
		}
		st.Entries++
		if st.Entries > maxEntries {
			return st, nil, errors.New("too many entries")
		}
		part, segs, err := splitName(h.Name, parts)
		if err != nil {
			return st, nil, err
		}
		if part == "keystore" {
			if len(segs) == 0 {
				if h.Typeflag != tar.TypeDir {
					return st, nil, errors.New("keystore root must be a directory")
				}
				continue
			}
			if len(segs) == 1 && segs[0] == "keys.json" {
				if h.Typeflag != tar.TypeReg {
					return st, nil, errors.New("keystore/keys.json must be a regular file")
				}
				b, err := io.ReadAll(io.LimitReader(tr, maxKeystoreBytes+1))
				if err != nil {
					return st, nil, err
				}
				if len(b) > maxKeystoreBytes {
					return st, nil, errors.New("keystore/keys.json too large")
				}
				ks = b
				st.Bytes += int64(len(b))
				continue
			}
			return st, nil, fmt.Errorf("unexpected entry in keystore part: %s", h.Name)
		}
		if len(segs) == 0 {
			continue
		}
		if err := extract(roots[part], segs, h, tr, own, &st); err != nil {
			return st, nil, fmt.Errorf("%s: %w", h.Name, err)
		}
	}
}

func extract(root int, segs []string, h *tar.Header, r io.Reader, own owner, st *stats) error {
	dfd, err := parentDir(root, segs[:len(segs)-1])
	if err != nil {
		return err
	}
	defer unix.Close(dfd)
	name := segs[len(segs)-1]
	mode := uint32(h.Mode) & 0o3777
	gid := own.gid(h.Gid)
	switch h.Typeflag {
	case tar.TypeDir:
		var s unix.Stat_t
		if err := unix.Fstatat(dfd, name, &s, unix.AT_SYMLINK_NOFOLLOW); err == nil && uint32(s.Mode)&unix.S_IFMT != unix.S_IFDIR {
			if err := removeEntry(dfd, name); err != nil {
				return err
			}
		}
		if err := unix.Mkdirat(dfd, name, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
			return err
		}
		cfd, err := openDir(dfd, name)
		if err != nil {
			return err
		}
		defer unix.Close(cfd)
		_ = unix.Fchown(cfd, -1, gid)
		return unix.Fchmod(cfd, mode)
	case tar.TypeReg:
		if err := removeEntry(dfd, name); err != nil {
			return err
		}
		fd, err := unix.Openat(dfd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
		if err != nil {
			return err
		}
		f := os.NewFile(uintptr(fd), name)
		n, err := io.Copy(f, r)
		if err == nil {
			_ = unix.Fchown(fd, -1, gid)
			err = unix.Fchmod(fd, mode&0o1777)
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		st.Bytes += n
		ts := []unix.Timespec{unix.NsecToTimespec(h.ModTime.UnixNano()), unix.NsecToTimespec(h.ModTime.UnixNano())}
		_ = unix.UtimesNanoAt(dfd, name, ts, unix.AT_SYMLINK_NOFOLLOW)
		return nil
	case tar.TypeSymlink:
		if h.Linkname == "" || len(h.Linkname) > maxName || strings.ContainsRune(h.Linkname, 0) {
			return errors.New("invalid link target")
		}
		if err := removeEntry(dfd, name); err != nil {
			return err
		}
		if err := unix.Symlinkat(h.Linkname, dfd, name); err != nil {
			return err
		}
		_ = unix.Fchownat(dfd, name, -1, gid, unix.AT_SYMLINK_NOFOLLOW)
		return nil
	default:
		st.Skipped++
		return nil
	}
}

func mtime(s *unix.Stat_t) time.Time { return time.Unix(s.Mtim.Unix()) }
