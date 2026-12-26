//go:build linux

package main

import (
	"bytes"
	"encoding/binary"
	"net"
	"time"

	"golang.org/x/sys/unix"
)

const (
	logdSocket = "/dev/socket/logdw"
	logTag     = "popcan-net"
	logInfo    = 4
	maxLogLine = 4000
)

// androidLog writes each line to Android's log, a ring buffer, through the logd socket at its path.
type androidLog string

func (l androidLog) Write(p []byte) (int, error) {
	c, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: string(l), Net: "unixgram"})
	if err != nil {
		return len(p), nil
	}
	defer c.Close()
	_ = c.SetWriteDeadline(time.Now().Add(time.Second))
	_, _ = c.Write(logEntry(time.Now(), p))
	return len(p), nil
}

func logEntry(at time.Time, line []byte) []byte {
	line = bytes.TrimPrefix(bytes.TrimRight(line, "\n"), []byte(logTag+": "))
	line = line[:min(len(line), maxLogLine)]
	b := []byte{0}
	b = binary.NativeEndian.AppendUint16(b, uint16(unix.Gettid()))
	b = binary.NativeEndian.AppendUint32(b, uint32(at.Unix()))
	b = binary.NativeEndian.AppendUint32(b, uint32(at.Nanosecond()))
	b = append(b, logInfo)
	b = append(b, logTag+"\x00"...)
	b = append(b, line...)
	return append(b, 0)
}
