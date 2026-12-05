//go:build !linux

package main

func main() {
	panic("popcan-web runs on Linux only")
}
