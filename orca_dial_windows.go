package main

import (
	"io"
	"os"
)

// Orca listens on a named pipe on Windows, which opens like a file.
func dialOrca(endpoint string) (io.ReadWriteCloser, error) {
	return os.OpenFile(endpoint, os.O_RDWR, 0)
}
