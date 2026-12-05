package main

import (
	"net"
	"strings"
	"time"
)

func dial(addr string) (net.Conn, error) {
	if strings.HasPrefix(addr, "@") {
		return net.DialTimeout("unix", addr, 5*time.Second)
	}
	return net.DialTimeout("tcp", addr, 5*time.Second)
}
