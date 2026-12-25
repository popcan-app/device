//go:build linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOnlyPollTakesTheTablesEvents(t *testing.T) {
	table, err := openTable()
	if err != nil {
		t.Fatal(err)
	}
	defer table.Close()
	infos, err := filepath.Glob("/proc/self/fdinfo/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range infos {
		info, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(info)) {
			f := strings.Fields(line)
			if len(f) > 1 && f[0] == "tfd:" && f[1] == fmt.Sprint(table.Fd()) {
				t.Errorf("the runtime's poller watches the mount table too: %s", line)
			}
		}
	}
}
