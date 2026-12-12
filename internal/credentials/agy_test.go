package credentials

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestAgyFileFallback(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	path := filepath.Join(t.TempDir(), ".gemini", "antigravity-cli", AgyTokenFileName)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	store := AgyStore{Path: path, native: true}
	before, err := store.Inspect()
	if err != nil || !before.Exists || before.native {
		t.Fatal("file login next to an empty keyring was not detected")
	}
}
func TestAgyKeyring(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	path := filepath.Join(t.TempDir(), ".gemini", "antigravity-cli", AgyTokenFileName)
	target := AgyStore{Path: path, native: true}
	first, err := target.Inspect()
	if err != nil || first.Exists || !first.native {
		t.Fatalf("expected an empty system store: %v", err)
	}
	if err := target.Install(first, []byte("test-new")); err != nil {
		t.Fatal(err)
	}
	if got, err := keyring.Get("gemini", "antigravity"); err != nil || got != "test-new" {
		t.Fatal("did not save in the system keyring")
	}
	second, err := target.Inspect()
	if err != nil || !second.Exists || !second.native {
		t.Fatal("did not detect keyring login")
	}
	if err := target.Install(first, []byte("stale")); err == nil {
		t.Fatal("overwrote new keyring login")
	}
	if err := target.Install(second, []byte("confirmed")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("created a file alongside a native login")
	}
	keyring.MockInitWithError(errors.New("locked"))
	if _, err := target.Inspect(); err == nil {
		t.Fatal("treated an unavailable keychain as empty")
	}
}
