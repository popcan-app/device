package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	maxAppList = 5000
	maxWrite   = 64 << 30
)

var appFileParts = []string{"data", "user_de", "external", "obb"}

type fileEntry struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

type listFilesResult struct {
	Part    string      `json:"part"`
	Path    string      `json:"path"`
	Entries []fileEntry `json:"entries"`
	Total   int         `json:"total"`
}

type statFileResult struct {
	Part  string `json:"part"`
	Path  string `json:"path"`
	Type  string `json:"type"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

type mkdirResult struct {
	Part    string `json:"part"`
	Path    string `json:"path"`
	Created bool   `json:"created"`
}

type moveResult struct {
	Part string `json:"part"`
	From string `json:"from"`
	To   string `json:"to"`
}

type deleteResult struct {
	Part    string `json:"part"`
	Path    string `json:"path"`
	Deleted int    `json:"deleted"`
}

type readHeader struct {
	OK     bool   `json:"ok"`
	Part   string `json:"part"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Total  int64  `json:"total"`
	Offset int64  `json:"offset"`
}

type writeResult struct {
	Part   string `json:"part"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Total  int64  `json:"total"`
	SHA256 string `json:"sha256"`
}

func normAppPart(raw string) (string, error) {
	if raw == "" {
		return "data", nil
	}
	if !slices.Contains(appFileParts, raw) {
		return "", fmt.Errorf("part must be data, user_de, external, or obb")
	}
	return raw, nil
}

func normAppPath(raw string) ([]string, string, error) {
	if len(raw) > maxName || strings.ContainsRune(raw, 0) {
		return nil, "", errors.New("path is too long or holds NUL")
	}
	var segs []string
	for seg := range strings.SplitSeq(raw, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return nil, "", errors.New("path must not contain ..")
		}
		segs = append(segs, seg)
	}
	if len(segs) > maxDepth {
		return nil, "", errors.New("directory tree too deep")
	}
	if len(segs) == 0 {
		return nil, "/", nil
	}
	return segs, "/" + path.Join(segs...), nil
}

func openPartRoot(l layout, pkg, part string) (int, *failure) {
	fd, err := unix.Open(l.root(part, pkg), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
			return -1, fail("not_found", "no %s storage for %s", part, pkg)
		}
		return -1, mapFSFailure(err, part)
	}
	return fd, nil
}

func mapFSFailure(err error, target string) *failure {
	switch {
	case errors.Is(err, unix.ENOENT):
		return fail("not_found", "nothing at %s", target)
	case errors.Is(err, unix.ENOTDIR):
		return fail("conflict", "%s is not a directory", target)
	case errors.Is(err, unix.EISDIR):
		return fail("conflict", "%s is a directory", target)
	case errors.Is(err, unix.ELOOP):
		return fail("rejected", "%s is a symlink", target)
	case errors.Is(err, unix.EEXIST), errors.Is(err, unix.ENOTEMPTY):
		return fail("conflict", "%s already exists or is not empty", target)
	case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM):
		return fail("rejected", "cannot access %s: %v", target, err)
	case errors.Is(err, unix.ENOSPC):
		return fail("storage", "no free space")
	default:
		return fail("internal", "%v", err)
	}
}

func openDirFailure(parentFD int, seg string, err error, rel string) *failure {
	if errors.Is(err, unix.ENOTDIR) {
		var s unix.Stat_t
		if serr := unix.Fstatat(parentFD, seg, &s, unix.AT_SYMLINK_NOFOLLOW); serr == nil && uint32(s.Mode)&unix.S_IFMT == unix.S_IFLNK {
			return fail("rejected", "%s is a symlink", rel)
		}
	}
	return mapFSFailure(err, rel)
}

func openRelDir(rootFD int, segs []string, rel string) (int, *failure) {
	fd, err := unix.Dup(rootFD)
	if err != nil {
		return -1, fail("internal", "%v", err)
	}
	for _, seg := range segs {
		next, err := openDir(fd, seg)
		if err != nil {
			f := openDirFailure(fd, seg, err, rel)
			unix.Close(fd)
			return -1, f
		}
		unix.Close(fd)
		fd = next
	}
	return fd, nil
}

func resolveParent(rootFD int, segs []string, create bool, gid int, rel string) (int, *failure) {
	fd, err := unix.Dup(rootFD)
	if err != nil {
		return -1, fail("internal", "%v", err)
	}
	for _, seg := range segs {
		next, err := openDir(fd, seg)
		if create && errors.Is(err, unix.ENOENT) {
			if merr := unix.Mkdirat(fd, seg, 0o700); merr != nil && !errors.Is(merr, unix.EEXIST) {
				f := mapFSFailure(merr, rel)
				unix.Close(fd)
				return -1, f
			}
			next, err = openDir(fd, seg)
			if err == nil {
				_ = unix.Fchown(next, -1, gid)
			}
		}
		if err != nil {
			f := openDirFailure(fd, seg, err, rel)
			unix.Close(fd)
			return -1, f
		}
		unix.Close(fd)
		fd = next
	}
	return fd, nil
}

func describeStat(s *unix.Stat_t) (string, int64, int64) {
	typ := "other"
	var size int64
	switch uint32(s.Mode) & unix.S_IFMT {
	case unix.S_IFDIR:
		typ = "dir"
	case unix.S_IFREG:
		typ = "file"
		size = s.Size
	case unix.S_IFLNK:
		typ = "link"
	}
	return typ, size, mtime(s).UnixMilli()
}

func listAppFiles(l layout, pkg, part, rawPath string, offset, limit int) (listFilesResult, *failure) {
	segs, rel, err := normAppPath(rawPath)
	if err != nil {
		return listFilesResult{}, fail("bad_params", "%v", err)
	}
	rootFD, f := openPartRoot(l, pkg, part)
	if f != nil {
		return listFilesResult{}, f
	}
	defer unix.Close(rootFD)
	dfd, f := openRelDir(rootFD, segs, rel)
	if f != nil {
		return listFilesResult{}, f
	}
	defer unix.Close(dfd)
	names, err := readNames(dfd)
	if err != nil {
		return listFilesResult{}, mapFSFailure(err, rel)
	}
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 500
	}
	limit = min(limit, maxAppList)
	entries := make([]fileEntry, 0, min(limit, max(0, len(names)-offset)))
	for i := offset; i < len(names) && len(entries) < limit; i++ {
		var s unix.Stat_t
		if err := unix.Fstatat(dfd, names[i], &s, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			continue
		}
		typ, size, mt := describeStat(&s)
		entries = append(entries, fileEntry{Name: names[i], Type: typ, Size: size, Mtime: mt})
	}
	return listFilesResult{Part: part, Path: rel, Entries: entries, Total: len(names)}, nil
}

// appUsage says how much disk each folder directly in a folder takes, without crossing links.
func appUsage(l layout, pkg, part, rawPath string) (listFilesResult, *failure) {
	segs, rel, err := normAppPath(rawPath)
	if err != nil {
		return listFilesResult{}, fail("bad_params", "%v", err)
	}
	rootFD, f := openPartRoot(l, pkg, part)
	if f != nil {
		return listFilesResult{}, f
	}
	defer unix.Close(rootFD)
	dfd, f := openRelDir(rootFD, segs, rel)
	if f != nil {
		return listFilesResult{}, f
	}
	defer unix.Close(dfd)
	names, err := readNames(dfd)
	if err != nil {
		return listFilesResult{}, mapFSFailure(err, rel)
	}
	entries := []fileEntry{}
	for _, name := range names {
		var s unix.Stat_t
		if unix.Fstatat(dfd, name, &s, unix.AT_SYMLINK_NOFOLLOW) != nil || uint32(s.Mode)&unix.S_IFMT != unix.S_IFDIR || len(entries) == maxAppList {
			continue
		}
		entries = append(entries, fileEntry{Name: name, Type: "dir", Size: diskUse(dfd, name, 0), Mtime: mtime(&s).UnixMilli()})
	}
	return listFilesResult{Part: part, Path: rel, Entries: entries, Total: len(entries)}, nil
}

func diskUse(dirfd int, name string, depth int) int64 {
	var s unix.Stat_t
	if depth >= maxDepth || unix.Fstatat(dirfd, name, &s, unix.AT_SYMLINK_NOFOLLOW) != nil {
		return 0
	}
	n := s.Blocks * 512
	if uint32(s.Mode)&unix.S_IFMT != unix.S_IFDIR {
		return n
	}
	fd, err := openDir(dirfd, name)
	if err != nil {
		return n
	}
	defer unix.Close(fd)
	names, err := readNames(fd)
	if err != nil {
		return n
	}
	for _, child := range names {
		n += diskUse(fd, child, depth+1)
	}
	return n
}

func statAppFile(l layout, pkg, part, rawPath string) (statFileResult, *failure) {
	segs, rel, err := normAppPath(rawPath)
	if err != nil {
		return statFileResult{}, fail("bad_params", "%v", err)
	}
	rootFD, f := openPartRoot(l, pkg, part)
	if f != nil {
		return statFileResult{}, f
	}
	defer unix.Close(rootFD)
	var s unix.Stat_t
	if len(segs) == 0 {
		if err := unix.Fstat(rootFD, &s); err != nil {
			return statFileResult{}, mapFSFailure(err, rel)
		}
	} else {
		dfd, f := openRelDir(rootFD, segs[:len(segs)-1], rel)
		if f != nil {
			return statFileResult{}, f
		}
		err = unix.Fstatat(dfd, segs[len(segs)-1], &s, unix.AT_SYMLINK_NOFOLLOW)
		unix.Close(dfd)
		if err != nil {
			return statFileResult{}, mapFSFailure(err, rel)
		}
	}
	typ, size, mt := describeStat(&s)
	return statFileResult{Part: part, Path: rel, Type: typ, Size: size, Mtime: mt}, nil
}

func partGID(part string, own owner) int {
	switch part {
	case "external":
		return own.gid(extDataRW)
	case "obb":
		return own.gid(extObbRW)
	default:
		return own.gid(0)
	}
}

func mkdirAppDir(l layout, pkg, part, rawPath string, own owner) (mkdirResult, *failure) {
	segs, rel, err := normAppPath(rawPath)
	if err != nil {
		return mkdirResult{}, fail("bad_params", "%v", err)
	}
	if len(segs) == 0 {
		return mkdirResult{Part: part, Path: "/", Created: false}, nil
	}
	rootFD, f := openPartRoot(l, pkg, part)
	if f != nil {
		return mkdirResult{}, f
	}
	defer unix.Close(rootFD)
	gid := partGID(part, own)
	dfd, f := resolveParent(rootFD, segs[:len(segs)-1], true, gid, rel)
	if f != nil {
		return mkdirResult{}, f
	}
	defer unix.Close(dfd)
	name := segs[len(segs)-1]
	var s unix.Stat_t
	if err := unix.Fstatat(dfd, name, &s, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if uint32(s.Mode)&unix.S_IFMT == unix.S_IFDIR {
			return mkdirResult{Part: part, Path: rel, Created: false}, nil
		}
		return mkdirResult{}, fail("conflict", "%s is not a directory", rel)
	} else if !errors.Is(err, unix.ENOENT) {
		return mkdirResult{}, mapFSFailure(err, rel)
	}
	if err := unix.Mkdirat(dfd, name, 0o700); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return mkdirResult{Part: part, Path: rel, Created: false}, nil
		}
		return mkdirResult{}, mapFSFailure(err, rel)
	}
	if cfd, err := openDir(dfd, name); err == nil {
		_ = unix.Fchown(cfd, -1, gid)
		unix.Close(cfd)
	}
	return mkdirResult{Part: part, Path: rel, Created: true}, nil
}

func moveAppFile(l layout, pkg, part, fromRaw, toRaw string, overwrite bool, own owner) (moveResult, *failure) {
	fromSegs, fromRel, err := normAppPath(fromRaw)
	if err != nil {
		return moveResult{}, fail("bad_params", "%v", err)
	}
	toSegs, toRel, err := normAppPath(toRaw)
	if err != nil {
		return moveResult{}, fail("bad_params", "%v", err)
	}
	if len(fromSegs) == 0 || len(toSegs) == 0 {
		return moveResult{}, fail("rejected", "the storage root can't be moved")
	}
	if strings.HasPrefix(toRel, fromRel+"/") {
		return moveResult{}, fail("bad_params", "can't move a directory into itself")
	}
	rootFD, f := openPartRoot(l, pkg, part)
	if f != nil {
		return moveResult{}, f
	}
	defer unix.Close(rootFD)
	fromDir, f := openRelDir(rootFD, fromSegs[:len(fromSegs)-1], fromRel)
	if f != nil {
		return moveResult{}, f
	}
	defer unix.Close(fromDir)
	fromName := fromSegs[len(fromSegs)-1]
	var srcStat unix.Stat_t
	if err := unix.Fstatat(fromDir, fromName, &srcStat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return moveResult{}, mapFSFailure(err, fromRel)
	}
	toDir, f := resolveParent(rootFD, toSegs[:len(toSegs)-1], true, partGID(part, own), toRel)
	if f != nil {
		return moveResult{}, f
	}
	defer unix.Close(toDir)
	toName := toSegs[len(toSegs)-1]
	if fromRel != toRel {
		var dstStat unix.Stat_t
		if err := unix.Fstatat(toDir, toName, &dstStat, unix.AT_SYMLINK_NOFOLLOW); err == nil {
			if !overwrite {
				return moveResult{}, fail("conflict", "%s exists", toRel)
			}
			if uint32(dstStat.Mode)&unix.S_IFMT == unix.S_IFDIR {
				if uint32(srcStat.Mode)&unix.S_IFMT != unix.S_IFDIR {
					return moveResult{}, fail("conflict", "%s is a directory", toRel)
				}
				cfd, err := openDir(toDir, toName)
				if err == nil {
					kids, rerr := readNames(cfd)
					unix.Close(cfd)
					if rerr == nil && len(kids) > 0 {
						return moveResult{}, fail("conflict", "%s is a directory that isn't empty", toRel)
					}
				}
			}
		} else if !errors.Is(err, unix.ENOENT) {
			return moveResult{}, mapFSFailure(err, toRel)
		}
		if err := unix.Renameat(fromDir, fromName, toDir, toName); err != nil {
			return moveResult{}, mapFSFailure(err, toRel)
		}
	}
	return moveResult{Part: part, From: fromRel, To: toRel}, nil
}

func deleteAppFile(l layout, pkg, part, rawPath string, recursive bool) (deleteResult, *failure) {
	segs, rel, err := normAppPath(rawPath)
	if err != nil {
		return deleteResult{}, fail("bad_params", "%v", err)
	}
	if len(segs) == 0 {
		return deleteResult{}, fail("rejected", "the storage root can't be deleted")
	}
	rootFD, f := openPartRoot(l, pkg, part)
	if f != nil {
		return deleteResult{}, f
	}
	defer unix.Close(rootFD)
	dfd, f := openRelDir(rootFD, segs[:len(segs)-1], rel)
	if f != nil {
		return deleteResult{}, f
	}
	defer unix.Close(dfd)
	name := segs[len(segs)-1]
	var s unix.Stat_t
	if err := unix.Fstatat(dfd, name, &s, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return deleteResult{}, mapFSFailure(err, rel)
	}
	if uint32(s.Mode)&unix.S_IFMT == unix.S_IFDIR && !recursive {
		cfd, err := openDir(dfd, name)
		if err != nil {
			return deleteResult{}, mapFSFailure(err, rel)
		}
		kids, rerr := readNames(cfd)
		unix.Close(cfd)
		if rerr != nil {
			return deleteResult{}, mapFSFailure(rerr, rel)
		}
		if len(kids) > 0 {
			return deleteResult{}, fail("conflict", "%s isn't empty; pass recursive", rel)
		}
	}
	n, err := removeCount(dfd, name, 0)
	if err != nil {
		return deleteResult{}, mapFSFailure(err, rel)
	}
	return deleteResult{Part: part, Path: rel, Deleted: n}, nil
}

func removeCount(dirfd int, name string, depth int) (int, error) {
	if depth >= maxDepth {
		return 0, errors.New("directory tree too deep")
	}
	var s unix.Stat_t
	if err := unix.Fstatat(dirfd, name, &s, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return 0, nil
		}
		return 0, err
	}
	deleted := 0
	if uint32(s.Mode)&unix.S_IFMT == unix.S_IFDIR {
		cfd, err := openDir(dirfd, name)
		if err != nil {
			return 0, err
		}
		names, err := readNames(cfd)
		if err == nil {
			for _, child := range names {
				n, rerr := removeCount(cfd, child, depth+1)
				deleted += n
				if rerr != nil {
					err = rerr
					break
				}
			}
		}
		unix.Close(cfd)
		if err != nil {
			return deleted, err
		}
		if err := unix.Unlinkat(dirfd, name, unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
			return deleted, err
		}
		return deleted + 1, nil
	}
	if err := unix.Unlinkat(dirfd, name, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return deleted, err
	}
	return deleted + 1, nil
}

func openAppFile(l layout, pkg, part, rawPath string) (*os.File, string, unix.Stat_t, *failure) {
	var s unix.Stat_t
	segs, rel, err := normAppPath(rawPath)
	if err != nil {
		return nil, rel, s, fail("bad_params", "%v", err)
	}
	if len(segs) == 0 {
		return nil, rel, s, fail("not_found", "no file %s", rel)
	}
	rootFD, failRes := openPartRoot(l, pkg, part)
	if failRes != nil {
		return nil, rel, s, failRes
	}
	defer unix.Close(rootFD)
	dfd, failRes := openRelDir(rootFD, segs[:len(segs)-1], rel)
	if failRes != nil {
		return nil, rel, s, failRes
	}
	defer unix.Close(dfd)
	fd, err := unix.Openat(dfd, segs[len(segs)-1], unix.O_RDONLY|unix.O_CLOEXEC|nofollow, 0)
	if errors.Is(err, unix.ENXIO) {
		return nil, rel, s, fail("rejected", "%s is not a regular file", rel)
	}
	if err != nil {
		return nil, rel, s, mapFSFailure(err, rel)
	}
	f := os.NewFile(uintptr(fd), rel)
	if err := unix.Fstat(fd, &s); err != nil {
		_ = f.Close()
		return nil, rel, s, fail("internal", "%v", err)
	}
	switch uint32(s.Mode) & unix.S_IFMT {
	case unix.S_IFREG:
		return f, rel, s, nil
	case unix.S_IFDIR:
		_ = f.Close()
		return nil, rel, s, fail("not_found", "no file %s", rel)
	default:
		_ = f.Close()
		return nil, rel, s, fail("rejected", "%s is not a regular file", rel)
	}
}

func forgetAppFile(l layout, pkg, part, rawPath string) *failure {
	f, _, s, failRes := openAppFile(l, pkg, part, rawPath)
	if failRes != nil {
		return failRes
	}
	defer f.Close()
	dropWritten(int(f.Fd()), s.Size)
	return nil
}

func readAppFile(out io.Writer, l layout, pkg, part, rawPath string, offset int64, size *int64) *failure {
	f, rel, s, failRes := openAppFile(l, pkg, part, rawPath)
	if failRes != nil {
		return failRes
	}
	defer f.Close()
	total := s.Size
	off := min(max(0, offset), total)
	n := total - off
	if size != nil && *size < n {
		n = *size
	}
	if off > 0 {
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return fail("internal", "%v", err)
		}
	}
	hdr, err := json.Marshal(readHeader{OK: true, Part: part, Path: rel, Size: n, Total: total, Offset: off})
	if err != nil {
		return fail("internal", "%v", err)
	}
	if _, err := out.Write(append(hdr, '\n')); err != nil {
		return fail("internal", "%v", err)
	}
	once := readOnce(f)
	defer once.drop()
	copied, err := io.CopyN(out, once, n)
	if err != nil && !errors.Is(err, io.EOF) {
		return fail("internal", "%v", err)
	}
	if copied < n {
		if _, err := io.CopyN(out, zeros{}, n-copied); err != nil {
			return fail("internal", "%v", err)
		}
	}
	return nil
}

func writeAppFile(in io.Reader, l layout, pkg, part, rawPath string, size int64, offset *int64, mkdirs bool, own owner) (writeResult, *failure) {
	segs, rel, err := normAppPath(rawPath)
	if err != nil {
		return writeResult{}, fail("bad_params", "%v", err)
	}
	if len(segs) == 0 {
		return writeResult{}, fail("conflict", "%s is a directory", rel)
	}
	rootFD, failRes := openPartRoot(l, pkg, part)
	if failRes != nil {
		return writeResult{}, failRes
	}
	defer unix.Close(rootFD)
	gid := partGID(part, own)
	dfd, failRes := resolveParent(rootFD, segs[:len(segs)-1], mkdirs, gid, rel)
	if failRes != nil {
		return writeResult{}, failRes
	}
	defer unix.Close(dfd)
	name := segs[len(segs)-1]
	var cur unix.Stat_t
	if err := unix.Fstatat(dfd, name, &cur, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		switch uint32(cur.Mode) & unix.S_IFMT {
		case unix.S_IFREG:
		case unix.S_IFDIR:
			return writeResult{}, fail("conflict", "%s is a directory", rel)
		case unix.S_IFLNK:
			return writeResult{}, fail("rejected", "%s is a symlink", rel)
		default:
			return writeResult{}, fail("rejected", "%s is not a regular file", rel)
		}
	} else if !errors.Is(err, unix.ENOENT) {
		return writeResult{}, mapFSFailure(err, rel)
	}
	fd, err := unix.Openat(dfd, name, unix.O_RDWR|unix.O_CREAT|unix.O_CLOEXEC|nofollow, 0o600)
	if err != nil {
		return writeResult{}, mapFSFailure(err, rel)
	}
	f := os.NewFile(uintptr(fd), rel)
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return writeResult{}, fail("internal", "%v", err)
	}
	if uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG {
		return writeResult{}, fail("rejected", "%s is not a regular file", rel)
	}
	_ = unix.Fchown(fd, -1, gid)
	var off int64
	if offset == nil {
		if err := f.Truncate(0); err != nil {
			return writeResult{}, fail("internal", "%v", err)
		}
	} else {
		off = *offset
		if off > st.Size {
			return writeResult{}, fail("bad_params", "offset is past the end of the file (%d bytes)", st.Size)
		}
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return writeResult{}, fail("internal", "%v", err)
		}
	}
	h := sha256.New()
	n, err := io.CopyN(f, io.TeeReader(in, h), size)
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return writeResult{}, fail("bad_params", "closed %d bytes short", size-n)
		}
		return writeResult{}, mapFSFailure(err, rel)
	}
	if err := f.Sync(); err != nil {
		return writeResult{}, mapFSFailure(err, rel)
	}
	if err := unix.Fstat(fd, &st); err != nil {
		return writeResult{}, fail("internal", "%v", err)
	}
	dropWritten(fd, size)
	return writeResult{
		Part:   part,
		Path:   rel,
		Size:   size,
		Total:  st.Size,
		SHA256: hex.EncodeToString(h.Sum(nil)),
	}, nil
}
