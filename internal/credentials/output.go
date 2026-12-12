package credentials

import (
	"errors"
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const AgyTokenFileName = "antigravity-oauth-token"

var errProtectedLogin = errors.New("the existing agy login is protected even with --force. Choose a separate export file")

func IsAgyTokenFile(path string) bool {
	return strings.EqualFold(strings.TrimRight(filepath.Base(path), " ."), AgyTokenFileName)
}

// A missing destination always requires exclusive creation, even with --force.
func MayReplaceDestination(path string, force bool) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check destination: %w", err)
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("destination exists and is not a regular file")
	}
	if runtime.GOOS == "windows" {
		// A DOS short name may refer to the live token file.
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return false, fmt.Errorf("resolve destination: %w", err)
		}
	}
	if IsAgyTokenFile(path) {
		return false, errProtectedLogin
	}
	if !force {
		return false, fmt.Errorf("file already exists: %s. Use --force to overwrite it", path)
	}
	// The active login may itself be a symlink pointing at the export.
	// Compare file identities without reading either credential.
	home, err := os.UserHomeDir()
	if err != nil {
		return false, fmt.Errorf("locate agy login before replacing export: %w", err)
	}
	active, err := os.Stat(filepath.Join(home, ".gemini", "antigravity-cli", AgyTokenFileName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("check agy login before replacing export: %w", err)
	}
	if active != nil && os.SameFile(info, active) {
		return false, errProtectedLogin
	}
	return true, nil
}

func WriteCredential(data []byte, output string, force bool) (string, error) {
	destination, err := filepath.Abs(output)
	if err != nil {
		return "", err
	}
	replace, err := MayReplaceDestination(destination, force)
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", fmt.Errorf("create destination directory: %w", err)
	}

	// Never truncate an export in place: it may be a hard link to agy's
	// current login. Prepare the complete replacement with private permissions.
	tmp, err := os.CreateTemp(parent, ".agy-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temporary credential: %w", err)
	}
	defer os.Remove(tmp.Name())
	if err := writePrivateFile(tmp, data); err != nil {
		return "", err
	}

	if replace {
		err = os.Rename(tmp.Name(), destination)
	} else {
		// Publish only if absent, even if another process just created the
		// login. Some removable volumes lack hard links.
		err = os.Link(tmp.Name(), destination)
		if err != nil && !errors.Is(err, os.ErrExist) {
			err = createExclusiveCopy(destination, data)
		}
	}
	if err != nil {
		return "", fmt.Errorf("save credential: %w", err)
	}
	return destination, nil
}

func createExclusiveCopy(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	created, _ := file.Stat()
	if err := writePrivateFile(file, data); err != nil {
		// Clean up our incomplete export if the name still refers to it.
		if current, statErr := os.Lstat(path); statErr == nil && created != nil && os.SameFile(created, current) {
			return errors.Join(err, os.Remove(path))
		}
		return err
	}
	return nil
}

func writePrivateFile(file *os.File, data []byte) error {
	err := file.Chmod(0o600)
	if err == nil {
		_, err = file.Write(data)
	}
	closeErr := file.Close()
	if err != nil {
		return fmt.Errorf("write private credential: %w", err)
	}
	return closeErr
}

func FileName(email string) (string, error) {
	address, err := mail.ParseAddress(email)
	if email == "" || len(email) > 240 || strings.Count(email, "@") != 1 || strings.Contains(email, "..") || strings.ContainsAny(email, `/\\:*?"<>|`) || err != nil || address.Address != email || address.Name != "" {
		return "", errors.New("Google UserInfo returned an email that is unsafe for a credential filename")
	}
	for _, char := range email {
		if char < '!' || char > '~' {
			return "", errors.New("Google UserInfo returned an email that is unsafe for a credential filename")
		}
	}
	return "antigravity-" + email + ".json", nil
}
