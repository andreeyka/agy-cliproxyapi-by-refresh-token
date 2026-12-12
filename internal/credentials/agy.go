package credentials

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
)

// agy keeps its login with go-keyring under this service and user, or in its
// token file on SSH, WSL, container and keyring-less hosts.
const (
	agyKeyringService = "gemini"
	agyKeyringUser    = "antigravity"
)

var ErrAgyLoginChanged = errors.New("the agy login changed during the operation. Check the current account and try again")

// AgyStore is the place agy reads its current login from.
type AgyStore struct {
	Path   string // token file
	native bool   // the host keyring takes precedence over the file
}

// AgyState is a snapshot of the current login, used to detect a concurrent change.
type AgyState struct {
	Exists bool
	native bool // the login is (or will be) kept in the system keyring
	Data   []byte
}

func (state AgyState) Location(store AgyStore) string {
	if state.native {
		return "system keyring"
	}
	return store.Path
}

func CurrentAgyStore() (AgyStore, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return AgyStore{}, fmt.Errorf("locate agy login: %w", err)
	}
	return AgyStore{
		Path:   filepath.Join(home, ".gemini", "antigravity-cli", AgyTokenFileName),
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

func (store AgyStore) readFile() ([]byte, bool, error) {
	info, err := os.Lstat(store.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("check agy login: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("agy login is not a regular file: %s", store.Path)
	}
	data, err := os.ReadFile(store.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read agy login: %w", err)
	}
	return data, true, nil
}

// Inspect reports where agy currently reads its login from, as agy itself
// does: the keyring when it holds a login, otherwise the token file.
func (store AgyStore) Inspect() (AgyState, error) {
	if store.native {
		marker := filepath.Join(filepath.Dir(store.Path), "cache", "antigravity-keyring-unavailable")
		if _, err := os.Stat(marker); err == nil {
			return AgyState{}, errors.New("agy recently fell back from the system keyring to its file, so the current login store is unclear. Run agy once and try again")
		}
		secret, err := keyring.Get(agyKeyringService, agyKeyringUser)
		if err == nil {
			return AgyState{Exists: true, native: true, Data: []byte(secret)}, nil
		}
		if !errors.Is(err, keyring.ErrNotFound) {
			return AgyState{}, fmt.Errorf("read agy login from the system keyring (unlock it and try again): %w", err)
		}
	}
	data, exists, err := store.readFile()
	if err != nil {
		return AgyState{}, err
	}
	// With no login anywhere, a native host gets a keyring login, as from agy login.
	return AgyState{Exists: exists, native: store.native && !exists, Data: data}, nil
}

// Install replaces the login only if it still matches the snapshot taken
// before the token exchange.
func (store AgyStore) Install(expected AgyState, data []byte) error {
	current, err := store.Inspect()
	if err != nil {
		return err
	}
	if current.Exists != expected.Exists || current.native != expected.native || !bytes.Equal(current.Data, expected.Data) {
		return ErrAgyLoginChanged
	}
	if current.native {
		if err := keyring.Set(agyKeyringService, agyKeyringUser, string(data)); err != nil {
			return fmt.Errorf("save agy login in the system keyring: %w", err)
		}
		return nil
	}
	return store.writeFile(current, data)
}

func (store AgyStore) writeFile(current AgyState, data []byte) error {
	parent := filepath.Dir(store.Path)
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
	if !current.Exists {
		// Publish only if agy has not created a login in the meantime.
		err = os.Link(tmp.Name(), store.Path)
		if errors.Is(err, os.ErrExist) {
			return ErrAgyLoginChanged
		}
		if err != nil {
			err = createExclusiveCopy(store.Path, data)
			if errors.Is(err, os.ErrExist) {
				return ErrAgyLoginChanged
			}
		}
	} else {
		// Recheck right before the atomic replacement.
		if latest, exists, readErr := store.readFile(); readErr != nil || !exists || !bytes.Equal(latest, current.Data) {
			return errors.Join(ErrAgyLoginChanged, readErr)
		}
		err = os.Rename(tmp.Name(), store.Path)
	}
	if err != nil {
		return fmt.Errorf("save agy login: %w", err)
	}
	return nil
}

// Remove signs agy out again, only if the login is still the expected one.
func (store AgyStore) Remove(expected AgyState) error {
	current, err := store.Inspect()
	if err != nil {
		return err
	}
	if !current.Exists || current.native != expected.native || !bytes.Equal(current.Data, expected.Data) {
		return ErrAgyLoginChanged
	}
	if current.native {
		if err := keyring.Delete(agyKeyringService, agyKeyringUser); err != nil {
			return fmt.Errorf("remove agy login from the system keyring: %w", err)
		}
		return nil
	}
	if err := os.Remove(store.Path); err != nil {
		return fmt.Errorf("remove agy login: %w", err)
	}
	return nil
}

// Backup keeps the replaced login next to agy's token file.
func (store AgyStore) Backup(state AgyState, now time.Time) (string, error) {
	if err := os.MkdirAll(filepath.Dir(store.Path), 0o700); err != nil {
		return "", fmt.Errorf("create agy directory: %w", err)
	}
	path := store.Path + ".backup-" + now.UTC().Format("20060102T150405Z")
	if err := createExclusiveCopy(path, state.Data); err != nil {
		return "", fmt.Errorf("back up the current agy login: %w", err)
	}
	return path, nil
}
