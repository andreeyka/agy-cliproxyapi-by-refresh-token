//go:build !linux && !darwin && !dragonfly && !freebsd && !netbsd && !openbsd && !windows

package cli

func terminalFD(fd uintptr) bool { return false }
