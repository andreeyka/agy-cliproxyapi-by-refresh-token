//go:build !windows

package main

import (
	"io"
	"net"
)

func dialOrca(endpoint string) (io.ReadWriteCloser, error) {
	return net.Dial("unix", endpoint)
}
