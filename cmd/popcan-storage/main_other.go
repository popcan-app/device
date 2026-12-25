//go:build !linux

package main

func main() {
	panic("popcan-storage runs on Linux only")
}
