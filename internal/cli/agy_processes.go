package cli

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
	var status string
	switch {
	case err != nil:
		status = "could not check for running agy sessions"
	case count == 0:
		return ""
	case count == 1:
		status = "1 agy process is running"
	default:
		status = fmt.Sprintf("%d agy processes are running", count)
	}
	return fmt.Sprintf("Warning: %s. New sessions may sign in as %s until the account switch finishes.\n", status, email)
}
