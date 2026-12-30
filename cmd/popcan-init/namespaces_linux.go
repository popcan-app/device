package main

import (
	"fmt"
	"runtime"
)

func refuseUserNamespaces() error {
	abis, ok := namespaceSyscalls[runtime.GOARCH]
	if !ok {
		return fmt.Errorf("no system call numbers for %s", runtime.GOARCH)
	}
	return installFilter(namespaceFilter(abis))
}
