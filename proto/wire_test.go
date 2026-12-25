package proto

import (
	"bufio"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		want    Message
		wantErr error
	}{
		{name: "reply", line: `{"id":7,"ok":true,"result":{"a":1}}`, want: Message{ID: 7, Reply: true, OK: true, Result: []byte(`{"a":1}`)}},
		{name: "reply without result", line: `{"id":7,"ok":true}` + "\n", want: Message{ID: 7, Reply: true, OK: true, Result: []byte(`{}`)}},
		{name: "error", line: `{"id":8,"ok":false,"error":{"code":"no_editor","message":"no field"}}`, want: Message{ID: 8, Reply: true, Err: &Error{Code: "no_editor", Message: "no field"}}},
		{name: "obscured", line: `{"id":8,"ok":false,"error":{"code":"rejected","message":"m","obscured":{"uid":1000,"package":"","window":"Dim Layer for - Task=42#153"}}}`, want: Message{ID: 8, Reply: true, Err: &Error{Code: CodeRejected, Message: "m", Obscured: &Obscured{UID: 1000, Window: "Dim Layer for - Task=42#153"}}}},
		{name: "obscured malformed", line: `{"id":8,"ok":false,"error":{"code":"rejected","obscured":{"uid":"x"}}}`, want: Message{ID: 8, Reply: true, Err: &Error{Code: CodeRejected}}},
		{name: "obscured on another code", line: `{"id":8,"ok":false,"error":{"code":"timeout","obscured":{"uid":1}}}`, want: Message{ID: 8, Reply: true, Err: &Error{Code: CodeTimeout}}},
		{name: "error without body", line: `{"id":8,"ok":false}`, want: Message{ID: 8, Reply: true, Err: &Error{Code: CodeInternal}}},
		{name: "bad code", line: `{"id":8,"ok":false,"error":{"code":"Not Found!"}}`, want: Message{ID: 8, Reply: true, Err: &Error{Code: CodeInternal}}},
		{name: "reply without id", line: `{"ok":false,"error":{"code":"bad_request"}}`, want: Message{Reply: true, Err: &Error{Code: CodeBadRequest}}},
		{name: "event", line: `{"event":"ui.changed","data":{"display":2}}`, want: Message{Event: "ui.changed", Data: []byte(`{"display":2}`)}},
		{name: "event without data", line: `{"event":"ime.finish"}`, want: Message{Event: "ime.finish", Data: []byte(`{}`)}},
		{name: "not an object", line: `[1]`, wantErr: ErrProtocol},
		{name: "empty", line: ``, wantErr: ErrProtocol},
		{name: "bad json", line: `{"id":`, wantErr: ErrProtocol},
		{name: "neither", line: `{"id":1}`, wantErr: ErrProtocol},
		{name: "string id", line: `{"id":"x","ok":true}`, wantErr: ErrProtocol},
		{name: "negative id", line: `{"id":-1,"ok":true}`, wantErr: ErrProtocol},
		{name: "bad event name", line: `{"event":"a b"}`, wantErr: ErrProtocol},
		{name: "event and ok", line: `{"event":"x","ok":true}`, wantErr: ErrProtocol},
		{name: "invalid utf8", line: "{\"event\":\"x\xff\"}", wantErr: ErrProtocol},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := Decode([]byte(tt.line))
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if m.ID != tt.want.ID || m.Reply != tt.want.Reply || m.OK != tt.want.OK || m.Event != tt.want.Event ||
				string(m.Result) != string(tt.want.Result) || string(m.Data) != string(tt.want.Data) {
				t.Fatalf("got %+v, want %+v", m, tt.want)
			}
			if !reflect.DeepEqual(m.Err, tt.want.Err) {
				t.Fatalf("err = %+v, want %+v", m.Err, tt.want.Err)
			}
		})
	}
}

func TestDecodeLongMessage(t *testing.T) {
	m, err := Decode([]byte(`{"id":1,"ok":false,"error":{"code":"internal","message":"` + strings.Repeat("я", 1000) + `"}}`))
	if err != nil || len(m.Err.Message) > maxMessage {
		t.Fatalf("message of %d bytes, err %v", len(m.Err.Message), err)
	}
}

func FuzzDecode(f *testing.F) {
	for _, s := range []string{
		`{"event":"hello","data":{"protocol":"popcan.device","version":1,"features":["ime"]}}`,
		`{"id":1,"ok":true,"result":{}}`,
		`{"id":2,"ok":false,"error":{"code":"not_found","message":"x"}}`,
		`{"event":"ui.changed","data":null}`,
		`{"id":18446744073709551615,"ok":true}`,
		"{\"event\":\"\xff\"}",
		`[]`, `null`, ``, `{"ok":"yes"}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := Decode(b)
		if err != nil {
			return
		}
		if m.Reply == (m.Event != "") {
			t.Fatalf("message is both or neither reply and event: %+v", m)
		}
		if m.Reply && !m.OK && (m.Err == nil || !validCode(m.Err.Code)) {
			t.Fatalf("failed reply without a valid code: %+v", m)
		}
		if m.Event != "" && !validName(m.Event) {
			t.Fatalf("invalid event name %q", m.Event)
		}
		if _, err := DecodeHello(m.Data); err == nil && m.Event == "" {
			return
		}
	})
}

func FuzzDecodeSideReply(f *testing.F) {
	for _, s := range []string{`{"ok":true,"size":3}`, `{"ok":false,"error":{"code":"busy","message":"x"}}`, `{"ok":false,"error":"no"}`, `{"ok":false}`, `x`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		raw, err := DecodeSideReply(b)
		if err == nil && raw == nil {
			t.Fatal("ok without a body")
		}
		if e, ok := errors.AsType[*Error](err); ok && !validCode(e.Code) {
			t.Fatalf("invalid code %q", e.Code)
		}
	})
}

func TestDecodeSideReply(t *testing.T) {
	tests := []struct {
		line, code string
	}{
		{`{"ok":true,"width":8}`, ""},
		{`{"ok":false,"error":{"code":"not_found","message":"x"}}`, CodeNotFound},
		{`{"ok":false,"error":"format: s16le"}`, CodeRejected},
		{`{"ok":false}`, CodeInternal},
		{`nope`, ""},
	}
	for _, tt := range tests {
		_, err := DecodeSideReply([]byte(tt.line))
		switch {
		case tt.line == "nope":
			if !errors.Is(err, ErrProtocol) {
				t.Errorf("%s: err = %v", tt.line, err)
			}
		case Code(err) != tt.code:
			t.Errorf("%s: code = %q, want %q", tt.line, Code(err), tt.code)
		}
	}
}

func TestReadLine(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader(strings.Repeat("a", 100)+"\nshort\n"+strings.Repeat("b", 50)), 16)
	if _, err := readLine(r, 64); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	r = bufio.NewReaderSize(strings.NewReader("short\npartial"), 16)
	if l, err := readLine(r, 64); err != nil || string(l) != "short\n" {
		t.Fatalf("line %q err %v", l, err)
	}
	if _, err := readLine(r, 64); err == nil {
		t.Fatal("a partial last line must fail")
	}
}

func TestEncodeRequest(t *testing.T) {
	b, err := encodeRequest(t.Context(), 3, "ui.find", map[string]string{"role": "button"})
	if err != nil || string(b) != `{"id":3,"method":"ui.find","params":{"role":"button"}}`+"\n" {
		t.Fatalf("%s %v", b, err)
	}
	b, err = encodeRequest(AsAgent(t.Context()), 4, "ui.tree", nil)
	if err != nil || string(b) != `{"id":4,"method":"ui.tree","as":"agent"}`+"\n" {
		t.Fatalf("%s %v", b, err)
	}
	if _, err := encodeRequest(t.Context(), 1, "bad name", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
	if _, err := encodeRequest(t.Context(), 1, "x", func() {}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

func TestHelloCheck(t *testing.T) {
	tests := []struct {
		data string
		ok   bool
	}{
		{`{"protocol":"popcan.device","version":1,"features":["ime","bad name"]}`, true},
		{`{"protocol":"popcan.device","version":2,"features":[]}`, false},
		{`{"protocol":"other","version":1}`, false},
		{`[]`, false},
	}
	for _, tt := range tests {
		h, err := DecodeHello([]byte(tt.data))
		if (err == nil) != tt.ok {
			t.Errorf("%s: err = %v", tt.data, err)
		}
		if err == nil && (h.Has("bad name") || !h.Has("ime") || h.Require("ime") != nil || h.Require("web") == nil) {
			t.Errorf("%s: features %v", tt.data, h.Features)
		}
	}
}

func TestOpt(t *testing.T) {
	tests := []struct {
		v    NetAppChoice
		want string
	}{
		{NetAppChoice{Package: "a"}, `{"package":"a"}`},
		{NetAppChoice{Package: "a", Route: Some("pl"), Mitm: Some(false)}, `{"package":"a","route":"pl","mitm":false}`},
		{NetAppChoice{Package: "a", Route: Clear[string](), MitmUntil: Clear[int64]()}, `{"package":"a","route":null,"mitmUntil":null}`},
		{NetAppChoice{Package: "a", DNS: Clear[bool]()}, `{"package":"a","dns":null}`},
	}
	for _, tt := range tests {
		b, err := jsonMarshal(tt.v)
		if err != nil || string(b) != tt.want {
			t.Errorf("got %s %v, want %s", b, err, tt.want)
		}
		var back NetAppChoice
		if err := jsonUnmarshal(b, &back); err != nil || back != tt.v {
			t.Errorf("round trip %+v != %+v (%v)", back, tt.v, err)
		}
	}
}

func TestRotation(t *testing.T) {
	for _, tt := range []struct {
		r    Rotation
		json string
	}{{Rotation{Auto: true}, `"auto"`}, {Rotation{Quarters: 3}, `3`}, {Rotation{}, `0`}} {
		b, err := jsonMarshal(tt.r)
		if err != nil || string(b) != tt.json {
			t.Errorf("%+v: %s %v", tt.r, b, err)
		}
		var back Rotation
		if err := jsonUnmarshal(b, &back); err != nil || back != tt.r {
			t.Errorf("%s: %+v %v", b, back, err)
		}
	}
	if _, err := jsonMarshal(Rotation{Quarters: 4}); err == nil {
		t.Error("rotation 4 must not encode")
	}
	var r Rotation
	if jsonUnmarshal([]byte(`"sideways"`), &r) == nil {
		t.Error("unknown rotation must not decode")
	}
}

func TestSelectorValidate(t *testing.T) {
	deep := &Selector{Has: &Selector{Has: &Selector{Has: &Selector{Has: &Selector{Role: "x"}}}}}
	tests := []struct {
		s  Selector
		ok bool
	}{
		{Selector{Role: "button", Near: &Selector{Text: "Sale"}}, true},
		{Selector{Near: &Selector{}, Above: &Selector{}}, false},
		{*deep, false},
		{Selector{Inside: &Selector{Has: &Selector{Text: "Sale"}}}, true},
	}
	for i, tt := range tests {
		if err := tt.s.Validate(); (err == nil) != tt.ok {
			t.Errorf("%d: err = %v", i, err)
		}
	}
}

func TestNetDNSSetJSON(t *testing.T) {
	tests := []struct {
		v    NetDNSSet
		want string
	}{
		{NetDNSSet{Port: Some(7053)}, `{"port":7053}`},
		{NetDNSSet{Port: Some(7053), All: Some(false)}, `{"port":7053,"all":false}`},
		{NetDNSSet{Port: Clear[int]()}, `{"port":null}`},
	}
	for _, tt := range tests {
		b, err := jsonMarshal(tt.v)
		if err != nil || string(b) != tt.want {
			t.Errorf("got %s %v, want %s", b, err, tt.want)
		}
	}
}

func TestCalendarCreatorJSON(t *testing.T) {
	u0, u10 := 0, 10
	for _, tt := range []struct {
		v    any
		want string
	}{
		{
			CalendarChange{LocalID: 1, LocalVersion: "abc123", CreatedBy: "com.example.app", User: &u0},
			`{"localId":1,"localVersion":"abc123","deleted":false,"createdBy":"com.example.app","user":0}`,
		},
		{
			CalendarEntry{LocalID: 2, Event: CalendarEvent{Title: "Sync", Start: 1000, End: 2000}, CreatedBy: "com.example.app", User: &u10},
			`{"localId":2,"event":{"title":"Sync","start":1000,"end":2000},"createdBy":"com.example.app","user":10}`,
		},
		{
			CalendarAckItem{LocalID: 1, LocalVersion: "abc123", ID: "e1", Version: "v1"},
			`{"localId":1,"localVersion":"abc123","id":"e1","version":"v1"}`,
		},
		{
			CalendarEventsQuery{Calendar: 7, After: 500, Limit: 100},
			`{"calendar":7,"after":500,"limit":100}`,
		},
		{
			CalendarEntry{LocalID: 9, Event: CalendarEvent{Start: 5000, End: 6000, Free: true, OriginalID: 8, OriginalStart: 1000}},
			`{"localId":9,"event":{"start":5000,"end":6000,"free":true,"originalId":8,"originalStart":1000}}`,
		},
		{
			AccountCalendar{LocalID: 7, Account: "ada@example.com", AccountType: "com.example", Name: "Work"},
			`{"localId":7,"account":"ada@example.com","accountType":"com.example","name":"Work","visible":false,"readOnly":false,"synced":false}`,
		},
	} {
		b, err := jsonMarshal(tt.v)
		if err != nil || string(b) != tt.want {
			t.Errorf("got %s (%v), want %s", b, err, tt.want)
		}
	}
}

func TestSimAndProfileAndAppFilesJSON(t *testing.T) {
	u := 10
	m := 300
	idle := 60
	for _, tt := range []struct {
		v    any
		want string
	}{
		{
			SimSet{Country: Some("jp"), Operator: Some("Mobile JP"), PhoneNumber: Some("+819012345678")},
			`{"country":"jp","operator":"Mobile JP","phoneNumber":"+819012345678"}`,
		},
		{
			SimSet{Reset: true},
			`{"reset":true}`,
		},
		{
			GCMSet{Mode: "synthetic"},
			`{"mode":"synthetic"}`,
		},
		{
			ServicesConfigure{MicroG: new(bool)},
			`{"microg":false}`,
		},
		{
			GoogleAccountAdd{},
			`{"display":0}`,
		},
		{
			ProfileStop{User: u},
			`{"user":10}`,
		},
		{
			ProfilePolicy{MaxClones: &m, IdleTimeoutSec: &idle},
			`{"maxClones":300,"idleTimeoutSec":60}`,
		},
		{
			AppFileMove{Package: "com.example.app", User: 10, Part: "data", From: "/a", To: "/b", Overwrite: true},
			`{"package":"com.example.app","user":10,"part":"data","from":"/a","to":"/b","overwrite":true}`,
		},
	} {
		b, err := jsonMarshal(tt.v)
		if err != nil || string(b) != tt.want {
			t.Errorf("got %s (%v), want %s", b, err, tt.want)
		}
	}
}
