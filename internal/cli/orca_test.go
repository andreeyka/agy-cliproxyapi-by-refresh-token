//go:build !windows

package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/andreeyka/agygate/internal/antigravity"
)

// fakeOrca answers like Orca's runtime, reading agy's login file the way
// "Save current account" does.
type fakeOrca struct {
	t        *testing.T
	login    string // agy's token file
	mu       sync.Mutex
	accounts []string
	calls    []string
	current  string // overrides the login Orca sees, when set
	failNew  bool   // refuse to save new@example.com
	rewrite  bool   // rewrite agy's login while saving it
	noSelect bool   // Orca without account switching
	saved    map[string][]byte
}

func startFakeOrca(t *testing.T, login string, accounts ...string) *fakeOrca {
	t.Helper()
	dir, err := os.MkdirTemp("", "orca") // unix socket paths are short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "rt.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	metadata, _ := json.Marshal(map[string]any{
		"authToken":  "secret-token",
		"transports": []map[string]string{{"kind": "websocket", "endpoint": "ws://127.0.0.1:1"}, {"kind": "unix", "endpoint": socket}},
	})
	if err := os.WriteFile(filepath.Join(dir, "orca-runtime.json"), metadata, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORCA_USER_DATA_PATH", dir)
	orca := &fakeOrca{t: t, login: login, accounts: accounts, saved: map[string][]byte{}}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go orca.serve(conn)
		}
	}()
	return orca
}

func (orca *fakeOrca) serve(conn net.Conn) {
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return
	}
	var request struct {
		ID, AuthToken, Method string
		Params                struct {
			Runtime         string
			Target          struct{ Runtime string }
			AccountID       string
			RunningSessions string
		}
	}
	if json.Unmarshal(line, &request) != nil || request.AuthToken != "secret-token" ||
		request.Params.Runtime != "host" && request.Params.Target.Runtime != "host" {
		orca.t.Errorf("bad request: %s", line)
		return
	}
	orca.mu.Lock()
	defer orca.mu.Unlock()
	orca.calls = append(orca.calls, request.Method)
	fail := func(message string) {
		fmt.Fprintf(conn, `{"id":%q,"ok":false,"error":{"code":"failed","message":%q}}`+"\n", request.ID, message)
	}
	if request.Method == "accounts.antigravitySelect" {
		if request.Params.RunningSessions != "keep" {
			orca.t.Errorf("select would disturb running sessions: %s", line)
		}
		index, err := strconv.Atoi(request.Params.AccountID)
		if orca.noSelect || err != nil || index < 0 || index >= len(orca.accounts) {
			fail("Antigravity account was not found.")
			return
		}
		os.WriteFile(orca.login, orca.saved[orca.accounts[index]], 0o600)
	}
	current := orca.current
	if data, err := os.ReadFile(orca.login); err == nil && current == "" {
		current = loginEmail(data)
		if request.Method == "accounts.antigravityAddCurrent" {
			if orca.failNew && current == "new@example.com" {
				fail("vault is locked")
				return
			}
			if orca.rewrite {
				data = append(bytes.TrimSpace(data), ' ')
				os.WriteFile(orca.login, data, 0o600)
			}
			if !orca.hasLocked(current) {
				orca.accounts = append(orca.accounts, current)
			}
			orca.saved[current] = data
		}
	}
	state := map[string]any{"accounts": []map[string]string{}, "currentAccount": nil, "agyInstalled": true}
	var list []map[string]string
	for i, email := range orca.accounts {
		list = append(list, map[string]string{"id": fmt.Sprint(i), "email": email})
	}
	state["accounts"] = list
	if current != "" {
		state["currentAccount"] = map[string]string{"email": current}
	}
	result, _ := json.Marshal(state)
	fmt.Fprintf(conn, `{"_keepalive":true}`+"\n"+`{"id":"other","ok":true,"result":{}}`+"\n"+`{"id":%q,"ok":true,"result":%s}`+"\n", request.ID, result)
}

func (orca *fakeOrca) hasLocked(email string) bool {
	for _, account := range orca.accounts {
		if account == email {
			return true
		}
	}
	return false
}

func (orca *fakeOrca) snapshot() ([]string, []string) {
	orca.mu.Lock()
	defer orca.mu.Unlock()
	return append([]string(nil), orca.accounts...), append([]string(nil), orca.calls...)
}

const oldLogin = `{"auth_method":"consumer","id_token_email":"old@example.com","token":{"access_token":"private-old","refresh_token":"private-old-refresh"}}`

func orcaTestHome(t *testing.T, existing bool) string {
	t.Helper()
	stubAgyProcesses(t, 0, nil)
	path := testAgyFile(t)
	if existing {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(oldLogin), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func runOrca(t *testing.T, client *antigravity.Client) (string, error) {
	t.Helper()
	var out, log bytes.Buffer
	err := run([]string{"--orca"}, nil, &out, &log, client, fixedNow)
	if out.Len() != 0 || strings.Contains(log.String(), "private-") || strings.Contains(log.String(), "secret-token") {
		t.Fatalf("unexpected output: %q %q", out.String(), log.String())
	}
	return log.String(), err
}

func assertLogin(t *testing.T, path string, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if want == "" {
		if !os.IsNotExist(err) {
			t.Fatalf("agy should be signed out: %v", err)
		}
		return
	}
	if err != nil || string(data) != want {
		t.Fatalf("agy login changed: %q %v", data, err)
	}
}

func TestOrcaAddKeepsCurrentLogin(t *testing.T) {
	for _, rewrite := range []bool{false, true} {
		path := orcaTestHome(t, true)
		orca := startFakeOrca(t, path)
		orca.rewrite = rewrite
		log, err := runOrca(t, agyTestClient(t, nil))
		if err != nil {
			t.Fatal(err)
		}
		accounts, calls := orca.snapshot()
		if strings.Join(accounts, ",") != "old@example.com,new@example.com" ||
			strings.Join(calls, ",") != "accounts.antigravityList,accounts.antigravityAddCurrent,accounts.antigravityAddCurrent,accounts.antigravitySelect" {
			t.Fatalf("unexpected Orca state: %v %v", accounts, calls)
		}
		want := oldLogin
		if rewrite {
			want += " "
		}
		assertLogin(t, path, want)
		if !strings.Contains(log, "Added new@example.com to Orca") {
			t.Fatalf("missing confirmation: %q", log)
		}
		if backups, _ := filepath.Glob(path + ".backup-*"); len(backups) != 0 {
			t.Fatal("left a credential backup after a clean run")
		}
	}
}

func TestOrcaAddWhenSignedOut(t *testing.T) {
	path := orcaTestHome(t, false)
	orca := startFakeOrca(t, path)
	log, err := runOrca(t, agyTestClient(t, nil))
	if err != nil || !strings.Contains(log, "This account is now active in agy.") {
		t.Fatalf("missing sign-in confirmation: %q, %v", log, err)
	}
	accounts, calls := orca.snapshot()
	if strings.Join(accounts, ",") != "new@example.com" || len(calls) != 2 {
		t.Fatalf("unexpected Orca state: %v %v", accounts, calls)
	}
	if data, err := os.ReadFile(path); err != nil || loginEmail(data) != "new@example.com" {
		t.Fatalf("agy should stay signed in to the new account: %v", err)
	}
}

func TestOrcaAddSignsOutAgainAfterFailure(t *testing.T) {
	path := orcaTestHome(t, false)
	orca := startFakeOrca(t, path)
	orca.failNew = true
	if _, err := runOrca(t, agyTestClient(t, nil)); err == nil || !strings.Contains(err.Error(), "vault is locked") {
		t.Fatalf("expected the Orca error: %v", err)
	}
	assertLogin(t, path, "")
}

func TestOrcaAddAlreadySaved(t *testing.T) {
	path := orcaTestHome(t, true)
	orca := startFakeOrca(t, path, "old@example.com", "NEW@example.com")
	log, err := runOrca(t, agyTestClient(t, nil))
	if err != nil || !strings.Contains(log, "already saved") {
		t.Fatalf("%v %q", err, log)
	}
	if _, calls := orca.snapshot(); len(calls) != 1 {
		t.Fatalf("changed Orca: %v", calls)
	}
	assertLogin(t, path, oldLogin)
}

func TestOrcaAddRefusesBeforeOAuth(t *testing.T) {
	blocked := antigravity.NewClient()
	blocked.HTTP.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("attempted OAuth")
		return nil, nil
	})

	path := orcaTestHome(t, true)
	t.Setenv("ORCA_USER_DATA_PATH", t.TempDir())
	if _, err := runOrca(t, blocked); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("expected Orca to be required: %v", err)
	}

	// Orca reads another store, e.g. the macOS keychain from an SSH session.
	path = orcaTestHome(t, false)
	orca := startFakeOrca(t, path)
	orca.current = "desktop@example.com"
	if _, err := runOrca(t, blocked); err == nil || !strings.Contains(err.Error(), "same environment") {
		t.Fatalf("expected a store mismatch: %v", err)
	}
	assertLogin(t, path, "")
}

func TestOrcaAddRestoresAfterFailure(t *testing.T) {
	path := orcaTestHome(t, true)
	orca := startFakeOrca(t, path)
	orca.failNew = true
	_, err := runOrca(t, agyTestClient(t, nil))
	if err == nil || !strings.Contains(err.Error(), "vault is locked") || !strings.Contains(err.Error(), "restored") {
		t.Fatalf("expected the Orca error: %v", err)
	}
	if accounts, _ := orca.snapshot(); strings.Join(accounts, ",") != "old@example.com" {
		t.Fatalf("unexpected Orca accounts: %v", accounts)
	}
	assertLogin(t, path, oldLogin)
}

func TestOrcaAddLeavesForeignLogin(t *testing.T) {
	path := orcaTestHome(t, true)
	startFakeOrca(t, path)
	// Someone signs agy in to another account while the token is exchanged.
	client := agyTestClient(t, func() {
		os.WriteFile(path, []byte(`{"id_token_email":"third@example.com"}`), 0o600)
	})
	if _, err := runOrca(t, client); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("ignored a concurrent sign-in: %v", err)
	}
	assertLogin(t, path, `{"id_token_email":"third@example.com"}`)
}

func stubAgyProcesses(t *testing.T, count int, err error) {
	t.Helper()
	original := countAgyProcesses
	countAgyProcesses = func() (int, error) { return count, err }
	t.Cleanup(func() { countAgyProcesses = original })
}

func TestOrcaAddWarnsAboutRunningAgy(t *testing.T) {
	for _, tc := range []struct {
		existing bool
		count    int
		err      error
		want     string
	}{
		{existing: true, count: 1, want: "1 agy process is running"},
		{existing: true, count: 2, want: "2 agy processes are running"},
		{existing: true, err: errors.New("no ps"), want: "could not check"},
		{existing: true},
		{existing: false, count: 2}, // nothing is switched back and forth
	} {
		path := orcaTestHome(t, tc.existing)
		stubAgyProcesses(t, tc.count, tc.err)
		startFakeOrca(t, path)
		log, err := runOrca(t, agyTestClient(t, nil))
		if err != nil {
			t.Fatal(err)
		}
		if tc.want == "" && strings.Contains(log, "Warning") || tc.want != "" && !strings.Contains(log, tc.want) {
			t.Errorf("%+v: unexpected log %q", tc, log)
		}
	}
}

func TestOrcaAddRestoresWithoutOrcaSelect(t *testing.T) {
	path := orcaTestHome(t, true)
	orca := startFakeOrca(t, path)
	orca.noSelect = true
	if _, err := runOrca(t, agyTestClient(t, nil)); err != nil {
		t.Fatal(err)
	}
	if accounts, _ := orca.snapshot(); strings.Join(accounts, ",") != "old@example.com,new@example.com" {
		t.Fatalf("unexpected Orca accounts: %v", accounts)
	}
	assertLogin(t, path, oldLogin)
}
