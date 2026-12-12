//go:build !linux && !darwin && !dragonfly && !freebsd && !netbsd && !openbsd && !windows

package main

func terminalFD(fd uintptr) bool { return false }
