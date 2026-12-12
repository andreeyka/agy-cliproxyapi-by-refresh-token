package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// countAgyProcesses reports how many Antigravity CLI processes are running.
// It is a variable so tests do not depend on the machine's processes.
var countAgyProcesses = func() (int, error) {
	switch runtime.GOOS {
	case "linux":
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return 0, err
		}
		count := 0
		for _, entry := range entries {
			if strings.Trim(entry.Name(), "0123456789") != "" {
				continue
			}
			name, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "comm"))
			if err == nil && strings.TrimSpace(string(name)) == "agy" {
				count++
			}
		}
		return count, nil
	case "windows":
		out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq agy.exe", "/FO", "CSV", "/NH").Output()
		if err != nil {
			return 0, err
		}
		return strings.Count(strings.ToLower(string(out)), `"agy.exe"`), nil
	}
	out, err := exec.Command("ps", "-axco", "comm=").Output()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, name := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(name) == "agy" {
			count++
		}
	}
	return count, nil
}

// agyRunningWarning is printed before agy is switched for a moment; empty
// when no agy session is running.
func agyRunningWarning(email string) string {
	count, err := countAgyProcesses()
	if err != nil {
		return fmt.Sprintf("Warning: could not check for running agy sessions. agy sessions started in the next few seconds may sign in as %s.\n", email)
	}
	if count == 0 {
		return ""
	}
	return fmt.Sprintf("Warning: agy is running (%d process(es)). agy sessions started in the next few seconds may sign in as %s. If a running session changes its login meanwhile, the switch stops and nothing is lost.\n", count, email)
}
