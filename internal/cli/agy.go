package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/andreeyka/agygate/internal/credentials"
)

// installAgy makes the login agy's current account. It touches only agy's own
// store and keeps a backup of a login it replaces.
func (cmd command) installAgy(force, interactive bool, stdin io.Reader) error {
	store, err := credentials.CurrentAgyStore()
	if err != nil {
		return err
	}
	before, err := store.Inspect()
	if err != nil {
		return err
	}
	if before.Exists && !force {
		if !interactive {
			return fmt.Errorf("agy is already signed in (%s). Use --force to back up and replace the current login", before.Location(store))
		}
		ok, err := confirm(lineReader(stdin), cmd.stderr, fmt.Sprintf("agy is already signed in (%s).\nAgyGate will save a backup in %s.\nReplace the current agy login?", before.Location(store), filepath.Dir(store.Path)))
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("canceled. The current agy login is unchanged")
		}
	}
	login, err := cmd.client.Login(context.Background(), cmd.token, cmd.now)
	if err != nil {
		return err
	}
	data, err := credentials.Marshal(credentials.Agy(login))
	if err != nil {
		return err
	}
	backup := ""
	if before.Exists {
		backup, err = store.Backup(before, cmd.now())
		if err != nil {
			return err
		}
	}
	if err := store.Install(before, data); err != nil {
		return err
	}
	if backup != "" {
		if _, err := fmt.Fprintf(cmd.stderr, "Warning: replaced the previous agy login. Backup saved to %s.\n", backup); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(cmd.stderr, "Signed in to agy as %s. Credentials stored in %s.\n", login.Email, before.Location(store))
	return err
}
