package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/andreeyka/agygate/internal/antigravity"
)

func fixedNow() time.Time {
	return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
}

func testClient(server *httptest.Server) *antigravity.Client {
	client := antigravity.NewClient()
	client.Endpoints = antigravity.Endpoints{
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

func TestHelpDoesNotMakeRequests(t *testing.T) {
	var stdout bytes.Buffer
	client := antigravity.NewClient()
	client.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected HTTP request")
		return nil, nil
	})}
	if err := run([]string{"--help"}, strings.NewReader(""), &stdout, io.Discard, client, fixedNow); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"AgyGate", "agygate [", "--cpa", "--orca", "--agy", "ANTIGRAVITY_REFRESH_TOKEN", "stdin", "CLIProxyAPI"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help is missing %q", want)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestInputErrorsGiveShortHints(t *testing.T) {
	t.Setenv("ANTIGRAVITY_REFRESH_TOKEN", "")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--unknown"}, "agygate --help"},
		{[]string{"private-token"}, "agygate --help"},
		{[]string{"--cpa"}, "ANTIGRAVITY_REFRESH_TOKEN"},
	} {
		var stdout bytes.Buffer
		err := run(tc.args, strings.NewReader("\n"), &stdout, io.Discard, nil, fixedNow)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-token") ||
			strings.Contains(err.Error(), usage) || stdout.Len() != 0 {
			t.Errorf("unexpected diagnostic for %v: %v, stdout %q", tc.args, err, stdout.String())
		}
	}
}

func tempHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	return dir
}

func TestModeFlagCombinations(t *testing.T) {
	tempHome(t)
	client := antigravity.NewClient()
	client.HTTP.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("attempted OAuth with conflicting flags")
		return nil, nil
	})
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--cpa", "--orca"}, "only one mode"},
		{[]string{"--cpa", "--agy"}, "only one mode"},
		{[]string{"--orca", "--agy"}, "only one mode"},
		{[]string{"--agy", "--stdout"}, "--agy"},
		{[]string{"--agy", "-o", "file.json"}, "--agy"},
		{[]string{"--cpa", "-o", "antigravity-oauth-token"}, "--agy"},
		{[]string{"--orca", "-o", "file.json"}, "not used with --orca"},
		{[]string{"--orca", "--stdout"}, "not used with --orca"},
		{[]string{"--orca", "--force"}, "not used with --orca"},
		{[]string{"--orca", "--add"}, "not defined"},
		{[]string{"--stdout", "-o", "file.json"}, "cannot be used together"},
	} {
		err := run(append([]string{"-t", "unused"}, tc.args...), nil, io.Discard, io.Discard, client, fixedNow)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: got %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestVersionDoesNotReadToken(t *testing.T) {
	t.Setenv("ANTIGRAVITY_REFRESH_TOKEN", "")
	var stdout, stderr bytes.Buffer
	input := strings.NewReader("private-token")
	err := run([]string{"--version"}, input, &stdout, &stderr, nil, fixedNow)
	if err != nil || !strings.HasPrefix(stdout.String(), "AgyGate ") || strings.TrimSpace(stdout.String()) == "AgyGate" ||
		input.Len() != len("private-token") || stderr.Len() != 0 {
		t.Fatalf("version output: %q, stderr: %q, err: %v", stdout.String(), stderr.String(), err)
	}
}
