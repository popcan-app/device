package proto

import (
	"encoding/json"
	"testing"
)

func jsonMarshal(v any) ([]byte, error)   { return json.Marshal(v) }
func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func TestHub(t *testing.T) {
	h := NewHub()
	all := h.Subscribe(0)
	ui := h.Subscribe(1, EventUIChanged)
	web := h.Subscribe(4, "web.*")
	h.Publish(Event{Name: EventUIChanged, Data: json.RawMessage(`{"display":1}`)})
	h.Publish(Event{Name: EventUIChanged, Data: json.RawMessage(`{"display":2}`)})
	h.Publish(Event{Name: "web.example", Data: json.RawMessage(`{}`)})
	h.Publish(Event{Name: "webx", Data: json.RawMessage(`{}`)})
	if len(all.C) != 4 || len(ui.C) != 1 || ui.Dropped() != 1 || len(web.C) != 1 {
		t.Fatalf("all %d, ui %d (dropped %d), web %d", len(all.C), len(ui.C), ui.Dropped(), len(web.C))
	}
	e := <-ui.C
	c, err := DecodeEvent[UIChanged](e)
	if err != nil || c.Display != 1 {
		t.Fatalf("%+v %v", c, err)
	}
	ui.Close()
	ui.Close()
	if _, ok := <-ui.C; ok {
		t.Fatal("closed subscription still delivers")
	}
	h.Close()
	if _, ok := <-web.C; !ok {
		t.Fatal("buffered event lost on close")
	}
	if _, ok := <-web.C; ok {
		t.Fatal("hub close must close subscriptions")
	}
	late := h.Subscribe(1)
	if _, ok := <-late.C; ok {
		t.Fatal("subscription after close must be closed")
	}
}

func TestHubCap(t *testing.T) {
	h := NewHub()
	for range MaxSubscriptions {
		h.Subscribe(1)
	}
	if _, ok := <-h.Subscribe(1).C; ok {
		t.Fatal("subscription beyond the cap must be closed")
	}
}

func TestTyped(t *testing.T) {
	tests := []struct {
		e    Event
		want any
	}{
		{Event{Name: EventNotificationRemoved, Data: json.RawMessage(`{"key":"k","reason":2}`)}, &NotificationRemoved{Key: "k", Reason: 2}},
		{Event{Name: EventNotificationRemoved, Data: json.RawMessage(`{"key":"10|k","user":10,"reason":2}`)}, &NotificationRemoved{Key: "10|k", User: 10, Reason: 2}},
		{Event{Name: EventContactsChanged, Data: json.RawMessage(`{"dirty":3}`)}, &Dirty{Dirty: 3}},
	}
	for _, tt := range tests {
		v, err := tt.e.Typed()
		if err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(v)
		b, _ := json.Marshal(tt.want)
		if string(a) != string(b) {
			t.Errorf("%s: %s, want %s", tt.e.Name, a, b)
		}
	}
	if _, err := (Event{Name: "nope", Data: json.RawMessage(`{}`)}).Typed(); err == nil {
		t.Error("unknown event must fail")
	}
	if _, err := (Event{Name: EventUIChanged, Data: json.RawMessage(`[]`)}).Typed(); err == nil {
		t.Error("malformed data must fail")
	}
}
