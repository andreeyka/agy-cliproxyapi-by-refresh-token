package credentials

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForceExportPreservesTargetOfActiveLoginSymlink(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	output := filepath.Join(dir, "orca-person@example.com.json")
	if err := os.WriteFile(output, []byte("active login"), 0o600); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(dir, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	if err := os.MkdirAll(filepath.Dir(active), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(output, active); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := WriteCredential([]byte("new login"), output, true); err == nil {
		t.Fatal("replaced the login through the target of its symlink")
	}
	data, err := os.ReadFile(active)
	if err != nil || string(data) != "active login" {
		t.Fatalf("active login changed: %v", err)
	}
}

func TestForceExportDoesNotTruncateLinkedLogin(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	active := filepath.Join(dir, "antigravity-oauth-token")
	if err := os.WriteFile(active, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "export.json")
	if err := os.Link(active, output); err != nil {
		t.Skipf("file system lacks hard links: %v", err)
	}
	if _, err := WriteCredential([]byte("export"), output, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(active)
	if err != nil || string(data) != "original" {
		t.Fatalf("a hard-linked export changed the original: %v", err)
	}
}

func TestWriteCredentialRequiresForceToOverwrite(t *testing.T) {
	output := filepath.Join(t.TempDir(), "credential.json")
	first := []byte(`{"refresh_token":"first"}`)
	if _, err := WriteCredential(first, output, false); err != nil {
		t.Fatal(err)
	}
	second := []byte(`{"refresh_token":"second"}`)
	if _, err := WriteCredential(second, output, false); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("unexpected overwrite error: %v", err)
	}
	if _, err := WriteCredential(second, output, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var saved ProxyCredential
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.RefreshToken != "second" {
		t.Fatalf("got refresh token %q, want second", saved.RefreshToken)
	}
}

func TestCredentialFileNameValidation(t *testing.T) {
	name, err := FileName("person@example.com")
	if err != nil || name != "antigravity-person@example.com.json" {
		t.Fatalf("unexpected filename %q, error %v", name, err)
	}
	for _, email := range []string{"../person@example.com", "person..name@example.com", "person@example.com/evil"} {
		if _, err := FileName(email); err == nil {
			t.Fatalf("unsafe email was accepted: %q", email)
		}
	}
}
