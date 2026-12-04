//go:build !linux

package main

func main() {
	panic("popcan-init runs on Linux only")
}
