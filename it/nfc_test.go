//go:build it && linux

package it

import (
	"bytes"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/device/proto"
)

func TestNFC(t *testing.T) {
	phase(t, "")
	ctx := ctxFor(t, 3*time.Minute)
	state, err := dev.NfcState(ctx)
	if err != nil || !state.Available || !state.Enabled {
		t.Fatalf("nfc.state: %+v %v", state, err)
	}
	// Android's NFC service lists the cards of a removed profile until a package changes, and asks which one to use.
	for _, on := range []bool{false, true} {
		if _, err := dev.AppsEnabledSet(ctx, proto.AppEnabled{Package: probePkg, Enabled: on}); err != nil {
			t.Fatal(err)
		}
	}
	const aid = "F0010203040506"
	time.Sleep(2 * time.Second)
	if state, err = dev.NfcState(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(state.HCE, func(s proto.HCEService) bool { return slices.Contains(s.AIDs, aid) }) {
		t.Fatalf("the probe's card service is not listed: %+v", state.HCE)
	}
	t.Cleanup(func() { _ = dev.NfcRemove(ctxFor(t, 10*time.Second), proto.NfcRemove{}) })

	if _, err := dev.NfcReader(ctx); err != nil {
		t.Fatal(err)
	}
	sel := []byte{0x00, 0xA4, 0x04, 0x00, 0x07, 0xF0, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x00}
	var answer proto.NfcAPDU
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		answer, err = dev.NfcTransceive(ctx, proto.NfcTransceive{Data: sel})
		if err == nil || time.Now().After(deadline) {
			break
		}
	}
	if err != nil || !bytes.Equal(answer.Data, []byte("PROBE\x90\x00")) {
		t.Errorf("the probe's card answered %q, %v", answer.Data, err)
	}
	if err := dev.NfcRemove(ctx, proto.NfcRemove{}); err != nil {
		t.Fatal(err)
	}

	since := time.Now().Add(-time.Second).UnixMilli()
	probe(t, 0, url.Values{"nfc": {"1"}})
	probeLog(t, since, func(s string) bool { return strings.Contains(s, "nfc enabled=true") }, 30*time.Second)
	for _, tag := range []struct {
		typ        int
		tech, want string
		record     proto.NdefRecord
	}{
		{2, "MifareUltralight", " ndef=https://example.com/tag wrote", proto.NdefRecord{URI: "https://example.com/tag"}},
		{4, "IsoDep", "hello tag wrote", proto.NdefRecord{Text: "hello tag", Lang: "en"}},
	} {
		since := time.Now().Add(-time.Second).UnixMilli()
		if _, err := dev.NfcTag(ctx, proto.NfcTag{Type: tag.typ, Records: []proto.NdefRecord{tag.record}}); err != nil {
			t.Fatal(err)
		}
		line := probeLog(t, since, func(s string) bool { return strings.Contains(s, "nfc tag ") && strings.Contains(s, tag.tech) }, 30*time.Second)
		if !strings.Contains(line, tag.want) {
			t.Errorf("a type %d tag: %s", tag.typ, line)
		}
		if err := dev.NfcRemove(ctx, proto.NfcRemove{}); err != nil {
			t.Fatal(err)
		}
	}
}
