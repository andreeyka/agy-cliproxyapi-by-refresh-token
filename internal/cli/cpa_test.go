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

func TestRunCreatesCompleteCredential(t *testing.T) {
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		switch request.URL.Path {
		case "/token":
			if err := request.ParseForm(); err != nil {
				t.Fatalf("parse token form: %v", err)
			}
			if request.Form.Get("grant_type") != "refresh_token" || request.Form.Get("refresh_token") != "refresh-input" {
				t.Fatalf("unexpected token form: %v", request.Form)
			}
			if request.Form.Get("client_id") == "" || request.Form.Get("client_secret") == "" {
				t.Fatal("OAuth client credentials were not sent")
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"access_token": "access-output",
				"expires_in":   3599,
				"token_type":   "Bearer",
			})
		case "/userinfo":
			if request.Header.Get("Authorization") != "Bearer access-output" {
				t.Fatalf("unexpected userinfo authorization: %s", request.Header.Get("Authorization"))
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{"email": "person@example.com"})
		case "/v1internal:loadCodeAssist":
			if request.Header.Get("Authorization") != "Bearer access-output" {
				t.Fatalf("unexpected Cloud Code authorization: %s", request.Header.Get("Authorization"))
			}
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatalf("decode loadCodeAssist request: %v", err)
			}
			metadata, _ := body["metadata"].(map[string]any)
			if metadata["ideType"] != "ANTIGRAVITY" {
				t.Fatalf("unexpected loadCodeAssist body: %v", body)
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"cloudaicompanionProject": map[string]any{"id": "project-output"},
			})
		default:
			t.Fatalf("unexpected request path: %s", request.URL.Path)
		}
	}))
	defer server.Close()

	output := filepath.Join(t.TempDir(), "credential.json")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run([]string{"--refresh-token", "refresh-input", "--output", output}, strings.NewReader(""), &stdout, &stderr, testClient(server), fixedNow)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if requests != 3 {
		t.Fatalf("got %d requests, want 3", requests)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var credential credentials.ProxyCredential
	if err := json.Unmarshal(data, &credential); err != nil {
		t.Fatal(err)
	}
	expected := credentials.ProxyCredential{
		Type:         "antigravity",
		AccessToken:  "access-output",
		RefreshToken: "refresh-input",
		ExpiresIn:    3599,
		Timestamp:    fixedNow().UnixMilli(),
		Expired:      "2026-12-04T12:59:59Z",
		Email:        "person@example.com",
		ProjectID:    "project-output",
	}
	if credential != expected {
		t.Fatalf("unexpected credential:\ngot  %#v\nwant %#v", credential, expected)
	}
	if !strings.Contains(stderr.String(), "person@example.com") {
		t.Fatalf("status does not contain email: %s", stderr.String())
	}
	if strings.Contains(stderr.String(), "refresh-input") || strings.Contains(stderr.String(), "access-output") {
		t.Fatal("status output contains a token")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(output)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("credential permissions are %o, want 600", info.Mode().Perm())
		}
	}
}

func TestRunProxyRotatesTokenAndOnboardsProject(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/token":
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"access_token":  "new-access",
				"refresh_token": "new-refresh",
				"expires_in":    60,
			})
		case "/userinfo":
			writeJSON(t, writer, http.StatusOK, map[string]any{"email": "person@example.com"})
		case "/v1internal:loadCodeAssist":
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"allowedTiers": []any{map[string]any{"id": "paid-tier", "isDefault": true}},
			})
		case "/v1internal:onboardUser":
			attempts++
			body, err := io.ReadAll(request.Body)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(body, []byte(`"tier_id":"paid-tier"`)) {
				t.Fatalf("unexpected onboardUser body: %s", body)
			}
			if attempts == 1 {
				writeJSON(t, writer, http.StatusOK, map[string]any{"done": false, "name": "operation/1"})
				return
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{
				"done":     true,
				"response": map[string]any{"projectId": "onboarded-project"},
			})
		default:
			t.Fatalf("unexpected request path: %s", request.URL.Path)
		}
	}))
	defer server.Close()

	var stdout bytes.Buffer
	if err := run([]string{"--cpa", "-t", "old-refresh", "--stdout"}, strings.NewReader(""), &stdout, io.Discard, testClient(server), fixedNow); err != nil {
		t.Fatal(err)
	}
	var credential credentials.ProxyCredential
	if err := json.Unmarshal(stdout.Bytes(), &credential); err != nil {
		t.Fatal(err)
	}
	if credential.RefreshToken != "new-refresh" || credential.ProjectID != "onboarded-project" {
		t.Fatalf("unexpected credential: %#v", credential)
	}
	if attempts != 2 {
		t.Fatalf("got %d onboarding attempts, want 2", attempts)
	}
}

func TestOAuthErrorIsReturnedWithoutCredential(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writeJSON(t, writer, http.StatusBadRequest, map[string]any{
			"error":             "invalid_grant",
			"error_description": "Bad Request",
		})
	}))
	defer server.Close()

	output := filepath.Join(t.TempDir(), "credential.json")
	err := run([]string{"-t", "revoked-token", "-o", output}, strings.NewReader(""), io.Discard, io.Discard, testClient(server), fixedNow)
	if err == nil || !strings.Contains(err.Error(), "invalid_grant: Bad Request") || !strings.Contains(err.Error(), "HTTP 400") {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, statErr := os.Stat(output); !os.IsNotExist(statErr) {
		t.Fatal("credential was written after an OAuth error")
	}
}

func TestRefreshTokenFromStdin(t *testing.T) {
	t.Setenv("ANTIGRAVITY_REFRESH_TOKEN", "")
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/token":
			if err := request.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if request.Form.Get("refresh_token") != "stdin-token" {
				t.Fatalf("unexpected token: %q", request.Form.Get("refresh_token"))
			}
			writeJSON(t, writer, http.StatusOK, map[string]any{"access_token": "access", "expires_in": 60})
		case "/userinfo":
			writeJSON(t, writer, http.StatusOK, map[string]any{"email": "person@example.com"})
		case "/v1internal:loadCodeAssist":
			writeJSON(t, writer, http.StatusOK, map[string]any{"project": "project"})
		default:
			t.Fatalf("unexpected request path: %s", request.URL.Path)
		}
	}))
	defer server.Close()

	var stdout bytes.Buffer
	err := run([]string{"--stdout"}, strings.NewReader("stdin-token\n"), &stdout, io.Discard, testClient(server), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	var credential credentials.ProxyCredential
	if err := json.Unmarshal(stdout.Bytes(), &credential); err != nil {
		t.Fatal(err)
	}
	if credential.RefreshToken != "stdin-token" {
		t.Fatalf("unexpected credential: %#v", credential)
	}
}

func TestProtectedLoginCanOnlyBeCreatedOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "antigravity-oauth-token")
	start := make(chan struct{})
	type result struct {
		data string
		err  error
	}
	results := make(chan result, 2)
	for _, data := range []string{"first login", "second login"} {
		go func(data string) {
			<-start
			_, err := credentials.WriteCredential([]byte(data), path, true)
			results <- result{data, err}
		}(data)
	}
	close(start)
	first, second := <-results, <-results
	if (first.err == nil) == (second.err == nil) {
		t.Fatalf("want exactly one successful create: %v, %v", first.err, second.err)
	}
	want := first.data
	if first.err != nil {
		want = second.data
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("winning login was not preserved: %v", err)
	}

	client := antigravity.NewClient()
	client.HTTP.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("attempted OAuth before declining to overwrite an existing agy login")
		return nil, nil
	})
	err = run([]string{"--cpa", "--force", "-t", "unused", "-o", path}, nil, io.Discard, io.Discard, client, fixedNow)
	if err == nil || !strings.Contains(err.Error(), "--agy") {
		t.Fatalf("expected a pointer to --agy: %v", err)
	}
}

func TestProxyRefusesEmptyAgyLoginPath(t *testing.T) {
	dir := tempHome(t)
	path := filepath.Join(dir, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	client := antigravity.NewClient()
	client.HTTP.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("attempted OAuth with a proxy profile bound for the agy store")
		return nil, nil
	})
	err := run([]string{"-t", "unused", "-o", path}, nil, io.Discard, io.Discard, client, fixedNow)
	if err == nil || !strings.Contains(err.Error(), "--agy") {
		t.Fatalf("expected a pointer to --agy: %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("empty agy store was changed")
	}
}
