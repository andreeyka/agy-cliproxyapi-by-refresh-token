package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func testAgyFile(t *testing.T) string {
	t.Helper()
	t.Setenv("SSH_CONNECTION", "test")
	t.Setenv("ANTIGRAVITY_REFRESH_TOKEN", "private-input")
	return filepath.Join(tempHome(t), ".gemini", "antigravity-cli", agyTokenFileName)
}

func agyTestClient(t *testing.T, duringLogin func()) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if duringLogin != nil {
				duringLogin()
			}
			io.WriteString(w, `{"access_token":"private-access","refresh_token":"private-rotated","expires_in":90}`)
		case "/userinfo":
			io.WriteString(w, `{"email":"new@example.com"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return testClient(server)
}

func TestAgyInstall(t *testing.T) {
	path := testAgyFile(t)
	var out, log bytes.Buffer
	install := func(client *Client, flags ...string) error {
		out.Reset()
		log.Reset()
		err := run(append([]string{"--agy"}, flags...), nil, &out, &log, client, fixedNow)
		if out.Len() != 0 || strings.Contains(log.String(), "private-") || strings.Contains(strings.ToLower(log.String()), "orca") {
			t.Fatal("unexpected output in agy mode")
		}
		return err
	}
	client := agyTestClient(t, nil)
	if err := install(client); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	var saved agyLogin
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.IDTokenEmail != "new@example.com" ||
		saved.AuthMethod != "consumer" || saved.Token.RefreshToken != "private-rotated" {
		t.Fatal("agy login was not installed")
	}
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("incorrect file permissions: %v", err)
	}
	if err := os.WriteFile(path, []byte("private-old"), 0600); err != nil {
		t.Fatal(err)
	}
	blocked := NewClient()
	blocked.HTTP.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("attempted OAuth without consent")
		return nil, nil
	})
	if err := install(blocked); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("missing warning for unattended replacement: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "private-old" {
		t.Fatal("overwrote login without consent")
	}
	for _, flags := range [][]string{{"--cpa"}, {"--orca"}, {"--stdout"}, {"-o", "file.json"}} {
		if err := install(blocked, flags...); err == nil || !strings.Contains(err.Error(), "--agy") {
			t.Errorf("--agy %v should be rejected: %v", flags, err)
		}
	}
	if err := install(client, "--force"); err != nil || !strings.Contains(log.String(), "Warning") {
		t.Fatalf("missing warning on confirmed replacement: %v %q", err, log.String())
	}
	if updated, err := os.ReadFile(path); err != nil || !bytes.Equal(data, updated) {
		t.Fatal("confirmed replacement failed")
	}
	backups, err := filepath.Glob(path + ".backup-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected one backup: %v %v", backups, err)
	}
	if old, err := os.ReadFile(backups[0]); err != nil || string(old) != "private-old" {
		t.Fatal("backup does not hold the replaced login")
	}
	if info, err := os.Stat(backups[0]); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("backup is not private")
	}
}

func TestAgyConfirmation(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	path := filepath.Join(tempHome(t), ".gemini", "antigravity-cli", agyTokenFileName)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	store := agyStore{path: path, native: true}
	before, err := store.inspect()
	if err != nil || !before.exists || before.native {
		t.Fatal("file login next to an empty keyring was not detected")
	}
	for reply, want := range map[string]bool{"\n": false, "n\n": false, "y\n": true, "да\n": true} {
		var prompt bytes.Buffer
		got, err := confirm(lineReader(strings.NewReader(reply)), &prompt, "Replace?")
		if err != nil || got != want || !strings.Contains(prompt.String(), "[y/N]") {
			t.Errorf("reply %q: got %v, %v", reply, got, err)
		}
	}
	if _, err := confirm(lineReader(strings.NewReader("")), io.Discard, "Replace?"); err == nil {
		t.Error("closed input was treated as consent")
	}
}

func TestAgyPreservesConcurrentLogin(t *testing.T) {
	for _, existing := range []bool{true, false} {
		path := testAgyFile(t)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if existing {
			if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		client := agyTestClient(t, func() {
			if err := os.WriteFile(path, []byte("new"), 0600); err != nil {
				t.Error(err)
			}
		})
		err := run([]string{"--agy", "--force"}, nil, io.Discard, io.Discard, client, fixedNow)
		if err == nil {
			t.Fatal("missed changed login")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "new" {
			t.Fatal("modified concurrent login")
		}
	}
}

func TestAgyKeyring(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	path := filepath.Join(tempHome(t), ".gemini", "antigravity-cli", agyTokenFileName)
	target := agyStore{path: path, native: true}
	first, err := target.inspect()
	if err != nil || first.exists || !first.native {
		t.Fatalf("expected an empty system store: %v", err)
	}
	if err := target.install(first, []byte("test-new")); err != nil {
		t.Fatal(err)
	}
	if got, err := keyring.Get("gemini", "antigravity"); err != nil || got != "test-new" {
		t.Fatal("did not save in the system keyring")
	}
	second, err := target.inspect()
	if err != nil || !second.exists || !second.native {
		t.Fatal("did not detect keyring login")
	}
	if err := target.install(first, []byte("stale")); err == nil {
		t.Fatal("overwrote new keyring login")
	}
	if err := target.install(second, []byte("confirmed")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("created a file alongside a native login")
	}
	keyring.MockInitWithError(errors.New("locked"))
	if _, err := target.inspect(); err == nil {
		t.Fatal("treated an unavailable keychain as empty")
	}
}
