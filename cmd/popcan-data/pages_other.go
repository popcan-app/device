//go:build !linux

package main

import "os"

type onceFile struct{ *os.File }

func (onceFile) drop() {}

func readOnce(f *os.File) onceFile { return onceFile{f} }

func dropWritten(int, int64) {}
