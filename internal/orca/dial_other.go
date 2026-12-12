//go:build !windows

package orca

import (
	"io"
	"net"
)

func dial(endpoint string) (io.ReadWriteCloser, error) {
	return net.Dial("unix", endpoint)
}
