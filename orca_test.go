package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
					t.Errorf("unexpected request for an Orca profile: %s", r.URL.Path)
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

func tempHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	return dir
}

func TestForceExportPreservesTargetOfActiveLoginSymlink(t *testing.T) {
	dir := tempHome(t)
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
	if _, err := writeCredential([]byte("new login"), output, true); err == nil {
		t.Fatal("replaced the login through the target of its symlink")
	}
	data, err := os.ReadFile(active)
	if err != nil || string(data) != "active login" {
		t.Fatalf("active login changed: %v", err)
	}
}

func TestForceExportDoesNotTruncateLinkedLogin(t *testing.T) {
	dir := tempHome(t)
	active := filepath.Join(dir, "antigravity-oauth-token")
	if err := os.WriteFile(active, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "export.json")
	if err := os.Link(active, output); err != nil {
		t.Skipf("file system lacks hard links: %v", err)
	}
	if _, err := writeCredential([]byte("export"), output, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(active)
	if err != nil || string(data) != "original" {
		t.Fatalf("a hard-linked export changed the original: %v", err)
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
			_, err := writeCredential([]byte(data), path, true)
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

	client := NewClient()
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
	client := NewClient()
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

func TestSelectFormat(t *testing.T) {
	for _, tc := range []struct {
		name, mode, reply, want string
		interactive, wantPrompt bool
	}{
		{name: "interactive proxy default", interactive: true, reply: "\n", want: formatProxy, wantPrompt: true},
		{name: "interactive Orca", interactive: true, reply: "2\r\n", want: formatOrca, wantPrompt: true},
		{name: "interactive agy", interactive: true, reply: "3\n", want: actionAgy, wantPrompt: true},
		{name: "removed import choice", interactive: true, reply: "4\n", wantPrompt: true},
		{name: "retry bad choice", interactive: true, reply: "9\n1\n", want: formatProxy, wantPrompt: true},
		{name: "cancel", interactive: true, wantPrompt: true},
		{name: "piped token", reply: "1//token\n", want: formatProxy},
		{name: "explicit Orca", mode: formatOrca, interactive: true, want: formatOrca},
		{name: "explicit CPA", mode: formatProxy, interactive: true, want: formatProxy},
		{name: "explicit agy", mode: actionAgy, interactive: true, want: actionAgy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.NewReader(tc.reply)
			var prompt bytes.Buffer
			got, err := selectFormat(tc.mode, tc.interactive, input, &prompt)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("got %q, %v", got, err)
			}
			if (prompt.Len() != 0) != tc.wantPrompt || (!tc.wantPrompt && input.Len() != len(tc.reply)) {
				t.Fatal("unexpected prompt or input consumed")
			}
		})
	}
}

func TestModeFlagCombinations(t *testing.T) {
	tempHome(t)
	client := NewClient()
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
