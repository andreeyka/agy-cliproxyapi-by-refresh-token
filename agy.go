package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/zalando/go-keyring"
)

// agy keeps its login with go-keyring under this service and user, or in its
// token file on SSH, WSL, container and keyring-less hosts.
const (
	agyKeyringService = "gemini"
	agyKeyringUser    = "antigravity"
)

var errAgyLoginChanged = errors.New("the agy login changed while the token was being exchanged. Nothing was replaced; run the command again")

// agyStore is the place agy reads its current login from.
type agyStore struct {
	path   string // token file
	native bool   // the host keyring takes precedence over the file
}

// agyState is a snapshot of the current login, used to detect a concurrent change.
type agyState struct {
	exists bool
	native bool // the login is (or will be) kept in the system keyring
	data   []byte
}

func (state agyState) location(store agyStore) string {
	if state.native {
		return "system keyring"
	}
	return store.path
}

func currentAgyStore() (agyStore, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return agyStore{}, fmt.Errorf("locate agy login: %w", err)
	}
	return agyStore{
		path:   filepath.Join(home, ".gemini", "antigravity-cli", agyTokenFileName),
		native: !agyUsesFileStore(),
	}, nil
}

// agyUsesFileStore mirrors how agy chooses between the keyring and its file.
func agyUsesFileStore() bool {
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
	default:
		return true
	}
	for _, item := range os.Environ() {
		name, value, _ := strings.Cut(item, "=")
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		switch name {
		case "SSH_TTY", "SSH_CLIENT", "SSH_CONNECTION", "WSL_DISTRO_NAME", "WSL_INTEROP":
			if value != "" {
				return true
			}
		}
	}
	if runtime.GOOS != "linux" {
		return false
	}
	switch os.Getenv("DBUS_SESSION_BUS_ADDRESS") {
	case "", "none:", "disabled:":
		bus, err := os.Stat(fmt.Sprintf("/run/user/%d/bus", os.Getuid()))
		if err != nil || bus.Mode()&os.ModeSocket == 0 {
			return true
		}
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	for path, markers := range map[string][]string{
		"/proc/1/cgroup":             {"docker", "containerd", "kubepods"},
		"/proc/sys/kernel/osrelease": {"microsoft", "wsl"},
	} {
		data, _ := os.ReadFile(path)
		text := strings.ToLower(string(data))
		for _, marker := range markers {
			if strings.Contains(text, marker) {
				return true
			}
		}
	}
	return false
}

func (store agyStore) readFile() ([]byte, bool, error) {
	info, err := os.Lstat(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("check agy login: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("agy login is not a regular file: %s", store.path)
	}
	data, err := os.ReadFile(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read agy login: %w", err)
	}
	return data, true, nil
}

// inspect reports where agy currently reads its login from, as agy itself
// does: the keyring when it holds a login, otherwise the token file.
func (store agyStore) inspect() (agyState, error) {
	if store.native {
		marker := filepath.Join(filepath.Dir(store.path), "cache", "antigravity-keyring-unavailable")
		if _, err := os.Stat(marker); err == nil {
			return agyState{}, errors.New("agy recently fell back from the system keyring to its file, so the current login store is unclear. Run agy once and try again")
		}
		secret, err := keyring.Get(agyKeyringService, agyKeyringUser)
		if err == nil {
			return agyState{exists: true, native: true, data: []byte(secret)}, nil
		}
		if !errors.Is(err, keyring.ErrNotFound) {
			return agyState{}, fmt.Errorf("read agy login from the system keyring (unlock it and try again): %w", err)
		}
	}
	data, exists, err := store.readFile()
	if err != nil {
		return agyState{}, err
	}
	// With no login anywhere, a native host gets a keyring login, as from agy login.
	return agyState{exists: exists, native: store.native && !exists, data: data}, nil
}

// install replaces the login only if it still matches the snapshot taken
// before the token exchange.
func (store agyStore) install(expected agyState, data []byte) error {
	current, err := store.inspect()
	if err != nil {
		return err
	}
	if current.exists != expected.exists || current.native != expected.native || !bytes.Equal(current.data, expected.data) {
		return errAgyLoginChanged
	}
	if current.native {
		if err := keyring.Set(agyKeyringService, agyKeyringUser, string(data)); err != nil {
			return fmt.Errorf("save agy login in the system keyring: %w", err)
		}
		return nil
	}
	return store.writeFile(current, data)
}

func (store agyStore) writeFile(current agyState, data []byte) error {
	parent := filepath.Dir(store.path)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("create agy directory: %w", err)
	}
	tmp, err := os.CreateTemp(parent, ".agy-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary agy login: %w", err)
	}
	defer os.Remove(tmp.Name())
	if err := writePrivateFile(tmp, data); err != nil {
		return err
	}
	if !current.exists {
		// Publish only if agy has not created a login in the meantime.
		err = os.Link(tmp.Name(), store.path)
		if errors.Is(err, os.ErrExist) {
			return errAgyLoginChanged
		}
		if err != nil {
			err = createExclusiveCopy(store.path, data)
			if errors.Is(err, os.ErrExist) {
				return errAgyLoginChanged
			}
		}
	} else {
		// Recheck right before the atomic replacement.
		if latest, exists, readErr := store.readFile(); readErr != nil || !exists || !bytes.Equal(latest, current.data) {
			return errors.Join(errAgyLoginChanged, readErr)
		}
		err = os.Rename(tmp.Name(), store.path)
	}
	if err != nil {
		return fmt.Errorf("save agy login: %w", err)
	}
	return nil
}

// remove signs agy out again, only if the login is still the expected one.
func (store agyStore) remove(expected agyState) error {
	current, err := store.inspect()
	if err != nil {
		return err
	}
	if !current.exists || current.native != expected.native || !bytes.Equal(current.data, expected.data) {
		return errAgyLoginChanged
	}
	if current.native {
		if err := keyring.Delete(agyKeyringService, agyKeyringUser); err != nil {
			return fmt.Errorf("remove agy login from the system keyring: %w", err)
		}
		return nil
	}
	if err := os.Remove(store.path); err != nil {
		return fmt.Errorf("remove agy login: %w", err)
	}
	return nil
}

// backup keeps the replaced login next to agy's token file.
func (store agyStore) backup(state agyState, now func() string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(store.path), 0o700); err != nil {
		return "", fmt.Errorf("create agy directory: %w", err)
	}
	path := store.path + ".backup-" + now()
	if err := createExclusiveCopy(path, state.data); err != nil {
		return "", fmt.Errorf("back up the current agy login: %w", err)
	}
	return path, nil
}
