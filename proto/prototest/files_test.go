package prototest

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestSavedFiles(t *testing.T) {
	st := Default()
	st.Profiles = []proto.Profile{{User: 0, Type: "owner", Running: true}, {User: 10, Type: "clone", Running: true}}
	s := New(st)
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := proto.Dial(ctx, s.Dialer(), proto.Options{Conns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sub := c.Subscribe(4, proto.EventFilesSaved)
	print := proto.SavedFile{User: 10, Package: "app.example", Kind: proto.SavedPrint, Path: "/Download/Invoice.pdf", Type: "application/pdf"}
	if _, err := s.SaveFile(print, []byte("%PDF-")); err != nil {
		t.Fatal(err)
	}
	e, err := proto.DecodeEvent[proto.FilesSaved](<-sub.C)
	if err != nil || len(e.Files) != 1 || e.Last != 1 || e.Files[0].Size != 5 || e.Files[0].User != 10 || e.Files[0].Package != "app.example" {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := c.FilesStat(ctx, proto.FilePath{Path: "/Download/Invoice.pdf"}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("the main user has the profile's file: %v", err)
	}
	if f, err := c.FilesStat(ctx, proto.FilePath{User: 10, Path: "/Download/Invoice.pdf"}); err != nil || f.Size != 5 {
		t.Fatalf("%+v %v", f, err)
	}
	r, err := proto.ReadFile(ctx, s.Dialer(), proto.FileRead{User: 10, Path: "/Download/Invoice.pdf"})
	if err != nil {
		t.Fatal(err)
	}
	if b, err := io.ReadAll(r); err != nil || string(b) != "%PDF-" {
		t.Fatalf("%q %v", b, err)
	}
	r.Close()
	if _, err := proto.WriteFile(ctx, s.Dialer(), proto.FileWrite{Path: "/Download/a.txt", Size: 1}, strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}
	if e, err := proto.DecodeEvent[proto.FilesSaved](<-sub.C); err != nil || !e.Files[0].Own || e.Files[0].Package != "" {
		t.Fatalf("%+v %v", e, err)
	}
	s.RecordFile(proto.SavedFile{Kind: proto.SavedByApp, Path: "/Pictures/b.jpg", Size: 2})
	if l, err := c.FilesRecent(ctx, proto.FilesRecentQuery{After: 1, Limit: 1}); err != nil || len(l.Files) != 1 || l.Files[0].ID != 2 || !l.More || l.Last != 3 {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := c.FilesList(ctx, proto.FilesList{User: 11}); !proto.IsCode(err, proto.CodeNotFound) {
		t.Fatalf("a profile that is not there: %v", err)
	}
}
