package main

import (
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestCardScript(t *testing.T) {
	s, err := parseCardScript([]byte(`{"00A4040007 A0000000041010": "6F10 9000", "00A4": "6A82", "80CA9F7F00": "0102 9000"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ apdu, want string }{
		{"00A4040007A000000004101000", "6F109000"},
		{"00A4040007A0000000031010", "6A82"},
		{"80CA9F7F00", "01029000"},
		{"00B0000000", "6A82"},
	} {
		if got := strings.ToUpper(hex.EncodeToString(s.answer(mustHex(t, tc.apdu)))); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.apdu, got, tc.want)
		}
	}
	for _, bad := range []string{`{"zz":"9000"}`, `{"00A4":"90"}`, `{"00A4":"x9000"}`, `[]`} {
		if _, err := parseCardScript([]byte(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestEmulateCard(t *testing.T) {
	script := cardScript{"00A4": {0x90, 0x00}}
	in := []message{
		reply(1, true, `{"id":"7"}`),
		event("nfc.apdu", `{"id":"6","seq":1,"data":"AKQ="}`),
		event("nfc.apdu", `{"id":"7","seq":3,"data":"AKQEAA=="}`),
		reply(2, true, `{}`),
		event("nfc.removed", `{"id":"7","kind":"card","reason":"portal"}`),
	}
	var sent []string
	send := func(method string, params any) error {
		b, _ := json.Marshal(params)
		sent = append(sent, method+" "+string(b))
		return nil
	}
	next := func() (message, error) {
		m := in[0]
		in = in[1:]
		return m, nil
	}
	err := emulateCard(send, next, script, map[string]any{"uid": "08112233"})
	if err == nil || !strings.Contains(err.Error(), "portal") {
		t.Fatalf("err %v", err)
	}
	want := []string{
		`nfc.card {"uid":"08112233"}`,
		`nfc.respond {"data":"kAA=","id":"7","seq":3}`,
	}
	if strings.Join(sent, "\n") != strings.Join(want, "\n") {
		t.Fatalf("sent\n%s", strings.Join(sent, "\n"))
	}
}

func FuzzDecodeAPDU(f *testing.F) {
	f.Add([]byte(`{"id":"7","seq":1,"data":"AKQ="}`))
	f.Add([]byte(`{"id":"","seq":-1}`))
	f.Add([]byte(`{"data":"!!"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		e, err := decodeAPDU(b)
		if err == nil && (e.ID == "" || e.Seq <= 0) {
			t.Fatalf("accepted %q", b)
		}
	})
}

func FuzzCardScript(f *testing.F) {
	f.Add([]byte(`{"00A4":"9000"}`), []byte{0x00, 0xA4, 0x04})
	f.Add([]byte(`{"":"6F00"}`), []byte{})
	f.Fuzz(func(t *testing.T, raw, apdu []byte) {
		s, err := parseCardScript(raw)
		if err != nil {
			return
		}
		if r := s.answer(apdu); len(r) < 2 {
			t.Fatalf("answer %x", r)
		}
	})
}

func reply(id int64, ok bool, result string) message {
	return message{ID: &id, OK: &ok, Result: json.RawMessage(result)}
}

func event(name, data string) message {
	return message{Event: name, Data: json.RawMessage(data)}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
