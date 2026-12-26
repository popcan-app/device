package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"slices"
	"strings"
	"testing"
)

const packages = `com.android.providers.downloads 10023 0 /data/user/0/com.android.providers.downloads media 3003
com.example.app 10123 0 /data/user/0/com.example.app default 3003
`

func TestAsker(t *testing.T) {
	for _, tt := range []struct {
		name string
		peer uint32
		ask  string
		want string
	}{
		{"an app", 10023, `{"uid":10123}`, "com.example.app"},
		{"its sandbox", 10023, `{"uid":20123,"host":"example.com"}`, "com.example.app"},
		{"the provider's own", 10023, `{"uid":10023}`, "com.android.providers.downloads"},
		{"a clone's", 1010023, `{"uid":1010123}`, "com.example.app"},
		{"a clone asks for the main user", 1010023, `{"uid":10123}`, ""},
		{"the main user asks for a clone", 10023, `{"uid":1010123}`, ""},
		{"an app asks", 10123, `{"uid":10123}`, ""},
		{"root asks", 0, `{"uid":10123}`, ""},
		{"system asks", 1000, `{"uid":10123}`, ""},
		{"for root", 10023, `{"uid":0}`, ""},
		{"an app asks for the system", 10123, `{"uid":1000}`, ""},
		{"a clone asks for the main user's system", 1010023, `{"uid":1000}`, ""},
		{"for the shell", 10023, `{"uid":2000}`, ""},
		{"for an isolated process", 10023, `{"uid":99001}`, ""},
		{"for nobody", 10023, `{"uid":10999}`, ""},
		{"no uid", 10023, `{}`, ""},
		{"more words in the host", 10023, `{"uid":10123,"host":"a ^ 0"}`, ""},
		{"an end in the host", 10023, `{"uid":10123,"host":"a\u0000b"}`, ""},
		{"no name in the host", 10023, `{"uid":10123,"host":"^"}`, ""},
		{"a long host", 10023, `{"uid":10123,"host":"` + strings.Repeat("a", 254) + `"}`, ""},
		{"not json", 10023, `uid`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var pkg string
			a, err := decodeAsk([]byte(tt.ask))
			if err == nil {
				pkg, err = asker(tt.peer, a, []byte(packages))
			}
			if pkg != tt.want || (err == nil) != (tt.want != "") {
				t.Fatalf("%q, %v", pkg, err)
			}
		})
	}
	for peer, ask := range map[uint32]string{10023: `{"uid":1000}`, 1010023: `{"uid":1001000}`} {
		a, err := decodeAsk([]byte(ask))
		if err == nil {
			_, err = asker(peer, a, []byte(packages))
		}
		if err != nil {
			t.Errorf("for the system: %v", err)
		}
	}
	if _, err := asker(10023, fetchAsk{UID: 10123}, nil); err == nil {
		t.Error("taken without a package list")
	}
}

func resolverAnswer(addrs ...[]byte) []byte {
	b := []byte(lookupDone)
	for _, a := range addrs {
		for _, n := range []uint32{1, 0, uint32(a[0]), 1, 6, uint32(len(a))} {
			b = binary.BigEndian.AppendUint32(b, n)
		}
		b = append(b, a...)
		b = binary.BigEndian.AppendUint32(b, 2)
		b = append(b, 'x', 0)
	}
	return binary.BigEndian.AppendUint32(b, 0)
}

func sockaddrs() (four, six []byte) {
	four = append(binary.NativeEndian.AppendUint16(nil, 2), 0, 0, 192, 0, 2, 7, 0, 0, 0, 0, 0, 0, 0, 0)
	six = append(binary.NativeEndian.AppendUint16(nil, 10), 0, 0, 0, 0, 0, 0, 0x20, 1, 0xd, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 9, 0, 0, 0, 0)
	return four, six
}

type exchange struct {
	bytes.Buffer
	in io.Reader
}

func (e *exchange) Read(b []byte) (int, error) { return e.in.Read(b) }

func TestAskResolver(t *testing.T) {
	four, six := sockaddrs()
	e := &exchange{in: bytes.NewReader(resolverAnswer(six, four))}
	got, err := askResolver(e, 100, "example.com")
	if err != nil || !slices.Equal(got, []string{"2001:db8::9", "192.0.2.7"}) {
		t.Fatalf("%v, %v", got, err)
	}
	if want := "getaddrinfo example.com ^ 1024 0 1 0 100\x00"; e.String() != want {
		t.Fatalf("asked %q, want %q", e.String(), want)
	}
	for name, b := range map[string][]byte{
		"nothing": nil, "refused": []byte("401\x00\x00\x00\x00\x04\x00\x00\x00\x07"), "no address": resolverAnswer(),
		"cut": resolverAnswer(four)[:30], "too many": resolverAnswer(slices.Repeat([][]byte{four}, maxAddresses+1)...),
		"too long": append(resolverAnswer()[:4], bytes.Repeat([]byte{0xff}, 64)...),
	} {
		if got, err := readAddresses(bytes.NewReader(b)); err == nil {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func FuzzReadAddresses(f *testing.F) {
	four, six := sockaddrs()
	f.Add(resolverAnswer(four, six))
	f.Fuzz(func(t *testing.T, b []byte) {
		if got, err := readAddresses(bytes.NewReader(b)); err == nil && (len(got) == 0 || len(got) > maxAddresses) {
			t.Fatalf("%d addresses", len(got))
		}
	})
}

func FuzzDecodeAsk(f *testing.F) {
	f.Add([]byte(`{"uid":10123,"net":100,"host":"example.com"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		if a, err := decodeAsk(b); err == nil && (!isAppOrSandboxUID(a.UID) && !isSystemUID(a.UID) || strings.ContainsAny(a.Host, " \x00\n")) {
			t.Fatalf("taken: %+v", a)
		}
	})
}
