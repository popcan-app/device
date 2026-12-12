package main

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	maxImagesListed  = 5000
	defaultImages    = 2000
	maxImagesScanned = 20000
	maxImageDepth    = 8
	minImageFile     = 64
	maxImageFile     = 16 << 20
	maxImageRead     = 6 << 20
	imageProbe       = 8 << 10
)

var imageRoots = []string{"cache", "app_webview", "files"}

type imageRequest struct {
	Path   string `json:"path,omitempty"`
	Offset int64  `json:"offset,omitempty"`
}

type cachedImage struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Mtime  int64  `json:"mtime"`
	Probed bool   `json:"probed"`
	Format string `json:"format,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Offset int64  `json:"offset,omitempty"`
}

type imageList struct {
	Images    []cachedImage `json:"images"`
	Truncated bool          `json:"truncated"`
}

type imageData struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Data []byte `json:"data"`
}

func imageMagic(b []byte) (string, bool) {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "png", true
	case len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff:
		return "jpeg", true
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "gif", true
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp", true
	}
	return "", false
}

func findImage(head []byte) (int, string) {
	for i := 0; i+12 <= len(head); i++ {
		switch head[i] {
		case 0x89, 0xff, 'G', 'R':
			if f, ok := imageMagic(head[i:]); ok {
				return i, f
			}
		}
	}
	return -1, ""
}

func webpSize(r io.ReaderAt) (int, int, bool) {
	b := make([]byte, 30)
	n, _ := r.ReadAt(b, 0)
	if n < 25 {
		return 0, 0, false
	}
	b = b[:n]
	switch string(b[12:16]) {
	case "VP8 ":
		if n < 30 || b[23] != 0x9d || b[24] != 0x01 || b[25] != 0x2a {
			return 0, 0, false
		}
		return int(binary.LittleEndian.Uint16(b[26:28]) & 0x3fff), int(binary.LittleEndian.Uint16(b[28:30]) & 0x3fff), true
	case "VP8L":
		if b[20] != 0x2f {
			return 0, 0, false
		}
		v := binary.LittleEndian.Uint32(b[21:25])
		return int(v&0x3fff) + 1, int(v>>14&0x3fff) + 1, true
	case "VP8X":
		if n < 30 {
			return 0, 0, false
		}
		w := int(b[24]) | int(b[25])<<8 | int(b[26])<<16
		h := int(b[27]) | int(b[28])<<8 | int(b[29])<<16
		return w + 1, h + 1, true
	}
	return 0, 0, false
}

func probeImage(f *os.File, size int64) (cachedImage, bool) {
	head := make([]byte, min(size, imageProbe))
	if _, err := io.ReadFull(f, head); err != nil {
		return cachedImage{}, false
	}
	off, format := findImage(head)
	if off < 0 {
		return cachedImage{}, false
	}
	sec := io.NewSectionReader(f, int64(off), size-int64(off))
	var w, h int
	if format == "webp" {
		var ok bool
		if w, h, ok = webpSize(sec); !ok {
			return cachedImage{}, false
		}
	} else {
		cfg, _, err := image.DecodeConfig(io.LimitReader(sec, maxImageFile))
		if err != nil {
			return cachedImage{}, false
		}
		w, h = cfg.Width, cfg.Height
	}
	if w <= 0 || h <= 0 || w > 1<<16 || h > 1<<16 {
		return cachedImage{}, false
	}
	return cachedImage{Format: format, Width: w, Height: h, Offset: int64(off)}, true
}

func findImages(l layout, pkg string, since int64, limit int) (imageList, error) {
	if limit <= 0 {
		limit = defaultImages
	}
	limit = min(limit, maxImagesListed)
	var all []cachedImage
	scanned := 0
	var walk func(dirfd int, rel string, depth int) error
	walk = func(dirfd int, rel string, depth int) error {
		names, err := readNames(dirfd)
		if err != nil {
			return err
		}
		for _, name := range names {
			if scanned >= maxImagesScanned {
				return nil
			}
			scanned++
			child := path.Join(rel, name)
			var s unix.Stat_t
			if err := unix.Fstatat(dirfd, name, &s, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				continue
			}
			switch uint32(s.Mode) & unix.S_IFMT {
			case unix.S_IFDIR:
				if depth+1 >= maxImageDepth {
					continue
				}
				cfd, err := openDir(dirfd, name)
				if err != nil {
					continue
				}
				err = walk(cfd, child, depth+1)
				unix.Close(cfd)
				if err != nil {
					return err
				}
			case unix.S_IFREG:
				if s.Size < minImageFile || s.Size > maxImageFile {
					continue
				}
				e := cachedImage{Path: "data/" + child, Size: s.Size, Mtime: mtime(&s).UnixMilli()}
				if e.Mtime >= since {
					probed, ok := probeAt(dirfd, name, s.Size)
					if !ok {
						continue
					}
					probed.Path, probed.Size, probed.Mtime = e.Path, e.Size, e.Mtime
					e = probed
					e.Probed = true
				}
				all = append(all, e)
			}
		}
		return nil
	}
	root, err := unix.Open(l.root("data", pkg), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) {
		return imageList{Images: []cachedImage{}}, nil
	}
	if err != nil {
		return imageList{}, err
	}
	defer unix.Close(root)
	for _, r := range imageRoots {
		fd, err := openDir(root, r)
		if err != nil {
			continue
		}
		err = walk(fd, r, 0)
		unix.Close(fd)
		if err != nil {
			return imageList{}, err
		}
	}
	slices.SortFunc(all, func(a, b cachedImage) int {
		if c := cmp.Compare(b.Mtime, a.Mtime); c != 0 {
			return c
		}
		return strings.Compare(a.Path, b.Path)
	})
	out := imageList{Images: all, Truncated: scanned >= maxImagesScanned}
	if len(all) > limit {
		out.Images, out.Truncated = all[:limit], true
	}
	if out.Images == nil {
		out.Images = []cachedImage{}
	}
	return out, nil
}

func probeAt(dirfd int, name string, size int64) (cachedImage, bool) {
	fd, err := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return cachedImage{}, false
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	return probeImage(f, size)
}

func imagePath(p string) ([]string, error) {
	part, segs, err := splitName(p, []string{"data"})
	if err != nil || part != "data" || len(segs) < 2 || len(segs) > maxImageDepth+1 || !slices.Contains(imageRoots, segs[0]) {
		return nil, errors.New("path must be a file under data/cache, data/app_webview or data/files")
	}
	return segs, nil
}

func readImage(l layout, pkg, p string, offset int64) (imageData, *failure) {
	segs, err := imagePath(p)
	if err != nil {
		return imageData{}, fail("bad_params", "%v", err)
	}
	if offset < 0 || offset > imageProbe {
		return imageData{}, fail("bad_params", "offset must be 0 to %d", imageProbe)
	}
	dir, err := unix.Open(l.root("data", pkg), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return imageData{}, fail("not_found", "no such file")
	}
	for _, s := range segs[:len(segs)-1] {
		next, err := openDir(dir, s)
		unix.Close(dir)
		if err != nil {
			return imageData{}, fail("not_found", "no such file")
		}
		dir = next
	}
	fd, err := unix.Openat(dir, segs[len(segs)-1], unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	unix.Close(dir)
	if err != nil {
		return imageData{}, fail("not_found", "no such file")
	}
	f := os.NewFile(uintptr(fd), "image")
	defer f.Close()
	var s unix.Stat_t
	if err := unix.Fstat(fd, &s); err != nil || uint32(s.Mode)&unix.S_IFMT != unix.S_IFREG {
		return imageData{}, fail("not_found", "no such file")
	}
	n := s.Size - offset
	if n <= 0 {
		return imageData{}, fail("rejected", "not an image")
	}
	if n > maxImageRead {
		return imageData{}, fail("rejected", "image larger than %d bytes", maxImageRead)
	}
	b := make([]byte, n)
	if _, err := f.ReadAt(b, offset); err != nil {
		return imageData{}, fail("internal", "read: %v", err)
	}
	if _, ok := imageMagic(b); !ok {
		return imageData{}, fail("rejected", "not an image")
	}
	return imageData{Path: p, Size: n, Data: b}, nil
}

func (r imageRequest) validate(op string) error {
	if op == "image" {
		if _, err := imagePath(r.Path); err != nil {
			return err
		}
		if r.Offset < 0 || r.Offset > imageProbe {
			return fmt.Errorf("offset must be 0 to %d", imageProbe)
		}
	}
	return nil
}
