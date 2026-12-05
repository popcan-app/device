//go:build !linux

package main

func main() {
	panic("popcan-net runs on Linux only")
}
