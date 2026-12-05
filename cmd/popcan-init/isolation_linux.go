//go:build linux

package main

import (
	"bytes"
	"fmt"
	"os/exec"
)

const netHelper = "/vendor/bin/popcan-net"

func isolateApps() error {
	out, err := exec.Command(netHelper, "-guard").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}
