package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fixedNow() time.Time {
	return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
}

func testClient(server *httptest.Server) *Client {
	client := NewClient()
	client.Endpoints = Endpoints{
		Token:          server.URL + "/token",
		UserInfo:       server.URL + "/userinfo",
		CloudCode:      server.URL,
		DailyCloudCode: server.URL,
	}
	client.Sleep = func(time.Duration) {}
	return client
}

func writeJSON(t *testing.T, writer http.ResponseWriter, status int, payload any) {
	t.Helper()
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	if err := json.NewEncoder(writer).Encode(payload); err != nil {
		t.Errorf("write mock response: %v", err)
	}
}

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
			if request.Form.Get("client_id") != clientID || request.Form.Get("client_secret") != clientSecret {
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
	var credential Credential
	if err := json.Unmarshal(data, &credential); err != nil {
		t.Fatal(err)
	}
	expected := Credential{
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
	var credential Credential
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

func TestWriteCredentialRequiresForceToOverwrite(t *testing.T) {
	output := filepath.Join(tempHome(t), "credential.json")
	first := []byte(`{"refresh_token":"first"}`)
	if _, err := writeCredential(first, output, false); err != nil {
		t.Fatal(err)
	}
	second := []byte(`{"refresh_token":"second"}`)
	if _, err := writeCredential(second, output, false); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("unexpected overwrite error: %v", err)
	}
	if _, err := writeCredential(second, output, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var saved Credential
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.RefreshToken != "second" {
		t.Fatalf("got refresh token %q, want second", saved.RefreshToken)
	}
}

func TestCredentialFileNameValidation(t *testing.T) {
	name, err := credentialFileName("person@example.com")
	if err != nil || name != "antigravity-person@example.com.json" {
		t.Fatalf("unexpected filename %q, error %v", name, err)
	}
	for _, email := range []string{"../person@example.com", "person..name@example.com", "person@example.com/evil"} {
		if _, err := credentialFileName(email); err == nil {
			t.Fatalf("unsafe email was accepted: %q", email)
		}
	}
}

func TestHelpDoesNotMakeRequests(t *testing.T) {
	var stdout bytes.Buffer
	client := NewClient()
	client.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected HTTP request")
		return nil, nil
	})}
	if err := run([]string{"--help"}, strings.NewReader(""), &stdout, io.Discard, client, fixedNow); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "CLIProxyAPI") {
		t.Fatalf("unexpected help: %s", stdout.String())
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
	var credential Credential
	if err := json.Unmarshal(stdout.Bytes(), &credential); err != nil {
		t.Fatal(err)
	}
	if credential.RefreshToken != "stdin-token" {
		t.Fatalf("unexpected credential: %#v", credential)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestTokenFormEncoding(t *testing.T) {
	form := url.Values{"refresh_token": {"1//token+with/special=characters"}}
	parsed, err := url.ParseQuery(form.Encode())
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Get("refresh_token") != "1//token+with/special=characters" {
		t.Fatal("refresh token form encoding changed the token")
	}
}
