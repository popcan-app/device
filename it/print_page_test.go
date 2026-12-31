//go:build it && linux

package it

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestPrintOfAPageInChromium(t *testing.T) {
	phase(t, "")
	needPrint(t)
	if !browserPrints(t) {
		t.Skip("this Chromium is built without printing")
	}
	n := strings.TrimSuffix(fresh("Page "), dnsSuffix)
	l, err := net.Listen("tcp", "127.0.0.1:"+webPort)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><title>%s</title><h1>Prints by itself</h1><script>onload = () => { print(); setInterval(print, 3000) }</script>`, n)
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	t.Cleanup(func() { _, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: chromiumPkg}) })
	s := watchSaved(t)
	if _, err := dev.BrowserOpen(ctxFor(t, time.Minute), proto.BrowserOpen{Display: 0, URL: "http://127.0.0.1:" + webPort + "/print"}); err != nil {
		t.Fatalf("browser.open: %v", err)
	}
	if f := s.one(0, "/Download/"+n+".pdf", pageTimeout); f.Package != chromiumPkg || f.Kind != proto.SavedPrint {
		t.Errorf("a print of a page: %+v", f)
	}
	isPDF(t, 0, "/Download/"+n+".pdf")
	time.Sleep(15 * time.Second)
	if got := downloads(t, 0, n); len(got) != 1 {
		t.Errorf("a page that nobody touches printed again: %q", got)
	}
	if _, err := dev.InputTap(ctxFor(t, time.Minute), proto.Tap{X: 540, Y: 1500}); err != nil {
		t.Fatal(err)
	}
	eventually(t, 50*time.Second, "the page prints once more after a tap", func() bool { return len(downloads(t, 0, n)) == 2 })
}
