//go:build it && linux

package it

import (
	"bytes"
	"net/url"
	"slices"
	"strconv"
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
	prof, err := dev.ProfilesEnsure(ctx, proto.ProfileEnsure{Name: "it-nfc", Fresh: true})
	if err != nil {
		t.Fatalf("profiles.ensure: %v", err)
	}
	removed := false
	t.Cleanup(func() {
		if !removed {
			_, _ = dev.ProfilesRemove(ctxFor(t, time.Minute), proto.ProfileRef{User: prof.User})
		}
	})
	if _, err := dev.ProfilesInstall(ctx, proto.ProfileInstall{User: prof.User, Package: probePkg}); err != nil {
		t.Fatalf("profiles.install: %v", err)
	}
	time.Sleep(3 * time.Second)
	if _, err := dev.ProfilesRemove(ctx, proto.ProfileRef{User: prof.User}); err != nil {
		t.Fatalf("profiles.remove: %v", err)
	}
	removed = true
	const aid = "F0010203040506"
	time.Sleep(2 * time.Second)
	if state, err = dev.NfcState(ctx); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(state.HCE, func(s proto.HCEService) bool { return slices.Contains(s.AIDs, aid) }) {
		t.Fatalf("the probe's card service is not listed: %+v", state.HCE)
	}
	t.Cleanup(func() {
		_ = dev.NfcRemove(ctxFor(t, 10*time.Second), proto.NfcRemove{})
		_, _ = dev.AppsStop(ctxFor(t, time.Minute), proto.PackageRef{Package: probePkg})
	})

	sel := []byte{0x00, 0xA4, 0x04, 0x00, 0x07, 0xF0, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x00}
	var answer proto.NfcAPDU
	for deadline := time.Now().Add(30 * time.Second); ; {
		if answer, err = tap(t, sel); err == nil || time.Now().After(deadline) {
			break
		}
	}
	if err != nil || !bytes.Equal(answer.Data, []byte("PROBE\x90\x00")) {
		t.Errorf("the probe's card answered %q, %v", answer.Data, err)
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
		_, took, _ := strings.Cut(line, " wrote ms=")
		if ms, err := strconv.Atoi(took); err != nil || ms < 15 {
			t.Errorf("a type %d tag was written faster than a real one: %s", tag.typ, line)
		}
		if err := dev.NfcRemove(ctx, proto.NfcRemove{}); err != nil {
			t.Fatal(err)
		}
	}
}

func tap(t *testing.T, apdu []byte) (proto.NfcAPDU, error) {
	t.Helper()
	ctx := ctxFor(t, 30*time.Second)
	if _, err := dev.NfcReader(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dev.NfcRemove(ctx, proto.NfcRemove{}) }()
	var answer proto.NfcAPDU
	var err error
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		answer, err = dev.NfcTransceive(ctx, proto.NfcTransceive{Data: apdu, TimeoutMs: 2000})
		if !proto.IsCode(err, proto.CodeNotReady) {
			break
		}
	}
	return answer, err
}
