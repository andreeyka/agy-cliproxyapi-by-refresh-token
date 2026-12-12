package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/andreeyka/agygate/internal/antigravity"
	"github.com/andreeyka/agygate/internal/credentials"
)

func testAgyFile(t *testing.T) string {
	t.Helper()
	t.Setenv("SSH_CONNECTION", "test")
	t.Setenv("ANTIGRAVITY_REFRESH_TOKEN", "private-input")
	return filepath.Join(tempHome(t), ".gemini", "antigravity-cli", credentials.AgyTokenFileName)
}

func agyTestClient(t *testing.T, duringLogin func()) *antigravity.Client {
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
	install := func(client *antigravity.Client, flags ...string) error {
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
	var saved credentials.AgyLogin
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
	blocked := antigravity.NewClient()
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

func TestAgyLoginFormat(t *testing.T) {
	for _, tc := range []struct {
		name, oauth, wantRefresh, wantID string
	}{
		{"rotated", `{"access_token":"new-access","refresh_token":"new-refresh","token_type":"Bearer","expires_in":90,"id_token":"returned-id"}`, "new-refresh", "returned-id"},
		{"unrotated", `{"access_token":"new-access","expires_in":90}`, "input-refresh", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := testAgyFile(t)
			t.Setenv("ANTIGRAVITY_REFRESH_TOKEN", "")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/token":
					if r.FormValue("refresh_token") != "input-refresh" {
						t.Error("wrong refresh token in exchange")
					}
					io.WriteString(w, tc.oauth)
				case "/userinfo":
					if r.Header.Get("Authorization") != "Bearer new-access" {
						t.Error("wrong bearer token in email lookup")
					}
					io.WriteString(w, `{"email":"person@example.com"}`)
				default:
					t.Errorf("unexpected request for an agy login: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			if err := run([]string{"--agy"}, strings.NewReader("input-refresh\n"), io.Discard, io.Discard, testClient(server), fixedNow); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			saved := bytes.NewReader(data)
			var profile struct {
				Method string `json:"auth_method"`
				Email  string `json:"id_token_email"`
				ID     string `json:"id_token"`
				Token  struct {
					Access    string `json:"access_token"`
					Refresh   string `json:"refresh_token"`
					Type      string `json:"token_type"`
					Expiry    string `json:"expiry"`
					ExpiresIn int64  `json:"expires_in"`
				} `json:"token"`
			}
			decoder := json.NewDecoder(saved)
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&profile); err != nil {
				t.Fatal(err)
			}
			if profile.Method != "consumer" || profile.Email != "person@example.com" || profile.ID != tc.wantID ||
				profile.Token.Access != "new-access" || profile.Token.Refresh != tc.wantRefresh || profile.Token.Type != "Bearer" ||
				profile.Token.Expiry != "2026-12-04T12:01:30Z" || profile.Token.ExpiresIn != 90 {
				t.Errorf("unexpected agy profile: %+v", profile)
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				t.Error("the login should be a single JSON document")
			}
		})
	}
}
