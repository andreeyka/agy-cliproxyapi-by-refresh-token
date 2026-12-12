package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// orcaRuntime talks to the local Orca app the way its own CLI does: one JSON
// request per line over a unix socket (named pipe on Windows), authorized by
// the token in Orca's runtime metadata file.
type orcaRuntime struct {
	endpoint string
	token    string
	timeout  time.Duration
}

type orcaAccount struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

type orcaAccountState struct {
	Accounts       []orcaAccount `json:"accounts"`
	CurrentAccount *struct {
		Email string `json:"email"`
	} `json:"currentAccount"`
	AgyInstalled *bool `json:"agyInstalled"`
}

func (state orcaAccountState) has(email string) bool {
	return state.id(email) != ""
}

func (state orcaAccountState) id(email string) string {
	for _, account := range state.Accounts {
		if email != "" && strings.EqualFold(account.Email, email) {
			return account.ID
		}
	}
	return ""
}

func (state orcaAccountState) current() string {
	if state.CurrentAccount == nil {
		return ""
	}
	return state.CurrentAccount.Email
}

var errOrcaUnavailable = errors.New("Orca is not running on this computer. Start Orca and try again")

func orcaUserDataPath() (string, error) {
	if path := os.Getenv("ORCA_USER_DATA_PATH"); path != "" {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "orca"), nil
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData == "" {
			return "", errors.New("APPDATA is not set, so Orca cannot be located")
		}
		return filepath.Join(appData, "orca"), nil
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	return filepath.Join(config, "orca"), nil
}

func connectOrca() (*orcaRuntime, error) {
	dir, err := orcaUserDataPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "orca-runtime.json"))
	if err != nil {
		return nil, errOrcaUnavailable
	}
	var metadata struct {
		AuthToken  string `json:"authToken"`
		Transports []struct {
			Kind     string `json:"kind"`
			Endpoint string `json:"endpoint"`
		} `json:"transports"`
	}
	if json.Unmarshal(data, &metadata) != nil || metadata.AuthToken == "" {
		return nil, errOrcaUnavailable
	}
	for _, transport := range metadata.Transports {
		if (transport.Kind == "unix" || transport.Kind == "named-pipe") && transport.Endpoint != "" {
			return &orcaRuntime{endpoint: transport.Endpoint, token: metadata.AuthToken, timeout: 2 * time.Minute}, nil
		}
	}
	return nil, errOrcaUnavailable
}

func (orca *orcaRuntime) call(method string, params, result any) error {
	conn, err := dialOrca(orca.endpoint)
	if err != nil {
		return errOrcaUnavailable
	}
	defer conn.Close()

	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return err
	}
	id := hex.EncodeToString(idBytes)
	request, err := json.Marshal(map[string]any{"id": id, "authToken": orca.token, "method": method, "params": params})
	if err != nil {
		return err
	}

	type outcome struct {
		result json.RawMessage
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		if _, err := conn.Write(append(request, '\n')); err != nil {
			done <- outcome{err: errOrcaUnavailable}
			return
		}
		reader := bufio.NewReaderSize(conn, 64<<10)
		for {
			line, err := reader.ReadBytes('\n')
			if err != nil && (len(line) == 0 || !errors.Is(err, io.EOF)) {
				done <- outcome{err: errors.New("Orca closed the connection without an answer")}
				return
			}
			var frame struct {
				ID        string          `json:"id"`
				OK        *bool           `json:"ok"`
				Result    json.RawMessage `json:"result"`
				Keepalive json.RawMessage `json:"_keepalive"`
				Error     struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(line, &frame) != nil {
				done <- outcome{err: errors.New("Orca returned an invalid answer")}
				return
			}
			if frame.Keepalive != nil || frame.ID != id || frame.OK == nil {
				continue
			}
			if !*frame.OK {
				message := frame.Error.Message
				if message == "" {
					message = frame.Error.Code
				}
				done <- outcome{err: fmt.Errorf("Orca: %s", message)}
				return
			}
			done <- outcome{result: frame.Result}
			return
		}
	}()

	select {
	case got := <-done:
		if got.err != nil {
			return got.err
		}
		if err := json.Unmarshal(got.result, result); err != nil {
			return errors.New("Orca returned an unexpected answer. Update Orca and try again")
		}
		return nil
	case <-time.After(orca.timeout):
		return errors.New("Orca did not answer in time. If macOS asked for keychain access, allow it and try again")
	}
}

var orcaHostTarget = map[string]string{"runtime": "host"}

func (orca *orcaRuntime) antigravityAccounts() (orcaAccountState, error) {
	var state orcaAccountState
	err := orca.call("accounts.antigravityList", orcaHostTarget, &state)
	return state, err
}

// saveCurrentAgyLogin is Orca's "Save current account" button.
func (orca *orcaRuntime) saveCurrentAgyLogin() (orcaAccountState, error) {
	var state orcaAccountState
	err := orca.call("accounts.antigravityAddCurrent", orcaHostTarget, &state)
	return state, err
}

// selectAntigravityAccount is Orca's account "Select" button. Running agy
// sessions keep the account they started with.
func (orca *orcaRuntime) selectAntigravityAccount(id string) (orcaAccountState, error) {
	var state orcaAccountState
	err := orca.call("accounts.antigravitySelect", map[string]any{
		"target":          orcaHostTarget,
		"accountId":       id,
		"runningSessions": "keep",
	}, &state)
	return state, err
}
