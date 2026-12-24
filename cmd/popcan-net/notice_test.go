package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"
)

func TestReconcileTellsThatTheStatusChanged(t *testing.T) {
	d, k := newDaemon(t)
	client, server := net.Pipe()
	served := make(chan struct{})
	go func() {
		defer close(served)
		d.serve(server)
	}()
	t.Cleanup(func() {
		client.Close()
		<-served
	})
	in := bufio.NewReader(client)
	read := func() (event string, st status) {
		t.Helper()
		_ = client.SetReadDeadline(time.Now().Add(5 * time.Second))
		line, err := in.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Event  string `json:"event"`
			Result status `json:"result"`
		}
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatal(err)
		}
		return m.Event, m.Result
	}
	ask := func(line string) status {
		t.Helper()
		if _, err := client.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
		event, st := read()
		if event != "" {
			t.Fatalf("event %q instead of a reply", event)
		}
		return st
	}

	k.fail = errors.New("busy")
	if st := ask(`{"method":"apply","params":{"routes":[{"id":"pl","tcp":7102}],"uids":{"10123":{"route":"pl"}}}}`); st.Applied {
		t.Fatalf("%+v", st)
	}
	d.reconcile()
	if st := ask(`{"method":"state"}`); st.Applied {
		t.Fatalf("%+v", st)
	}
	k.fail = nil
	d.reconcile()
	if event, _ := read(); event != "state" {
		t.Fatalf("event %q after the kernel took the rules", event)
	}
	if st := ask(`{"method":"state"}`); !st.Applied || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	d.reconcile()
	if st := ask(`{"method":"state"}`); st.Available.DNS {
		t.Fatalf("%+v", st)
	}
	k.dns = true
	d.reconcile()
	if event, _ := read(); event != "state" {
		t.Fatalf("event %q after lookups could be matched", event)
	}
}

func TestReconcileDoesNotWaitForAClientThatStoppedReading(t *testing.T) {
	d, k := newDaemon(t)
	client, server := net.Pipe()
	served := make(chan struct{})
	go func() {
		defer close(served)
		d.serve(server)
	}()
	if _, err := client.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 6 {
			k.fail = nil
			if i%2 == 0 {
				k.fail = errors.New("busy")
			}
			k.broken = true
			d.reconcile()
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("reconcile waits for a client")
	}
	client.Close()
	server.Close()
	<-served
}
