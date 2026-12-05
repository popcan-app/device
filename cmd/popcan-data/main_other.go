//go:build !linux

package main

func main() {
	panic("popcan-data runs on Linux only")
}
