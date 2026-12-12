package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCountAgyProcessesFindsRunningAgy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a copy of sleep named agy")
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep is unavailable")
	}
	before, err := countAgyProcesses()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(sleep)
	if err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(t.TempDir(), "agy")
	if err := os.WriteFile(fake, data, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(fake, "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	if after, err := countAgyProcesses(); err != nil || after != before+1 {
		t.Fatalf("running agy not found: %d -> %d, %v", before, after, err)
	}
}
