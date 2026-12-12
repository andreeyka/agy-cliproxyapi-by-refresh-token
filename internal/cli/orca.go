package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/andreeyka/agygate/internal/credentials"
	"github.com/andreeyka/agygate/internal/orca"
)

// loginEmail reads the email agy keeps with a login, if any.
func loginEmail(data []byte) string {
	var login struct {
		Email string `json:"id_token_email"`
	}
	if json.Unmarshal(data, &login) != nil {
		return ""
	}
	return login.Email
}

// addToOrca saves the account in Orca through "Save current account" without
// changing agy's current login: Orca first saves the current login, agy is
// switched to the new account just long enough for Orca to save it, and the
// previous login is then put back. When agy had no login, the new account
// stays signed in.
func (cmd command) addToOrca() error {
	app, err := orca.Connect()
	if err != nil {
		return err
	}
	accounts, err := app.AntigravityAccounts()
	if err != nil {
		return err
	}
	if accounts.AgyInstalled != nil && !*accounts.AgyInstalled {
		return errors.New("Orca could not find Antigravity CLI (agy). Install agy and try again")
	}
	store, err := credentials.CurrentAgyStore()
	if err != nil {
		return err
	}
	before, err := store.Inspect()
	if err != nil {
		return err
	}
	if err := sameAgyLogin(before, accounts.Current(), false); err != nil {
		return err
	}

	login, err := cmd.client.Login(context.Background(), cmd.token, cmd.now)
	if err != nil {
		return err
	}
	if accounts.Has(login.Email) {
		_, err := fmt.Fprintf(cmd.stderr, "%s is already saved in Orca. Nothing changed.\n", login.Email)
		return err
	}
	data, err := credentials.Marshal(credentials.Agy(login))
	if err != nil {
		return err
	}

	previous := "signed out"
	previousID := ""
	if before.Exists {
		if _, err := io.WriteString(cmd.stderr, agyRunningWarning(login.Email)); err != nil {
			return err
		}
		// The current login goes into Orca first, so it can never be lost.
		saved, err := app.SaveCurrentAgyLogin()
		if err != nil {
			return fmt.Errorf("save the current agy account in Orca (nothing was changed): %w", err)
		}
		previous = saved.Current()
		previousID = saved.ID(previous)
		if previous == "" || previousID == "" {
			return errors.New("Orca did not confirm saving the current agy account. Nothing was changed")
		}
		latest, err := store.Inspect()
		if err != nil {
			return err
		}
		// Orca may rewrite the login it saves; it must still be the same account.
		if !latest.Exists || !bytes.Equal(latest.Data, before.Data) &&
			(loginEmail(before.Data) == "" || !strings.EqualFold(loginEmail(latest.Data), loginEmail(before.Data))) {
			return credentials.ErrAgyLoginChanged
		}
		before = latest
		if err := sameAgyLogin(latest, previous, true); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(cmd.stderr, "Saved the current agy account %s in Orca.\n", previous); err != nil {
			return err
		}
	}

	if err := store.Install(before, data); err != nil {
		return err
	}
	saved, saveErr := app.SaveCurrentAgyLogin()
	if saveErr == nil && (!strings.EqualFold(saved.Current(), login.Email) || !saved.Has(login.Email)) {
		saveErr = errors.New("Orca saved a different account than the one just installed")
	}
	if saveErr == nil && !before.Exists {
		// agy had no login, so the new account simply stays signed in.
		_, err = fmt.Fprintf(cmd.stderr, "Added %s to Orca. This account is now active in agy.\n", login.Email)
		return err
	}
	if err := switchBack(app, store, before, previousID, previous, login.Email); err != nil {
		return restoreFailed(store, before, previous, err, saveErr == nil, cmd.now)
	}
	if saveErr != nil {
		return fmt.Errorf("add %s to Orca (agy was restored to %s): %w", login.Email, previous, saveErr)
	}
	_, err = fmt.Fprintf(cmd.stderr, "Added %s to Orca. Restored the previous agy account (%s).\n", login.Email, previous)
	return err
}

// sameAgyLogin refuses when Orca sees another agy login than this process,
// for example from an SSH session into a computer whose Orca uses the keychain.
// Orca's list may omit a login it could not read without a keychain prompt,
// so a missing current account counts only once Orca has actually saved it.
func sameAgyLogin(state credentials.AgyState, orcaCurrent string, saved bool) error {
	mine := ""
	if state.Exists {
		mine = loginEmail(state.Data)
	}
	switch {
	case !state.Exists && orcaCurrent == "",
		state.Exists && orcaCurrent == "" && !saved,
		state.Exists && (mine == "" || strings.EqualFold(mine, orcaCurrent)):
		return nil
	}
	if orcaCurrent == "" {
		orcaCurrent = "no login"
	}
	if !state.Exists {
		mine = "no login"
	}
	return fmt.Errorf("Orca reports %s for agy, but this terminal reports %s. Run AgyGate in the same environment as Orca", orcaCurrent, mine)
}

// switchBack returns agy to the previous account through Orca's own account
// switch, so Orca also records it as the current account. Running sessions are
// kept. Writing the previous login directly is the fallback.
func switchBack(app *orca.Runtime, store credentials.AgyStore, before credentials.AgyState, previousID, previous, email string) error {
	isPrevious := func() bool {
		current, err := store.Inspect()
		if err != nil || !current.Exists {
			return false
		}
		if mine := loginEmail(current.Data); mine != "" {
			return strings.EqualFold(mine, previous)
		}
		return bytes.Equal(current.Data, before.Data)
	}
	if _, err := app.SelectAntigravityAccount(previousID); err == nil && isPrevious() {
		return nil
	}
	err := restoreAgyLogin(store, before, email)
	if err != nil && isPrevious() {
		return nil // Orca switched back after all
	}
	return err
}

// restoreAgyLogin puts the previous login back, replacing only the account
// this run installed (Orca may have rewritten it while saving).
func restoreAgyLogin(store credentials.AgyStore, before credentials.AgyState, email string) error {
	current, err := store.Inspect()
	if err != nil {
		return err
	}
	if !current.Exists || !strings.EqualFold(loginEmail(current.Data), email) {
		return credentials.ErrAgyLoginChanged
	}
	if before.Exists {
		return store.Install(current, before.Data)
	}
	return store.Remove(current)
}

func restoreFailed(store credentials.AgyStore, before credentials.AgyState, previous string, cause error, added bool, now func() time.Time) error {
	result := "The new account was not added to Orca"
	if added {
		result = "The new account was added to Orca"
	}
	if !before.Exists {
		return fmt.Errorf("%s, but agy could not be signed out again: %w", result, cause)
	}
	message := fmt.Sprintf("%s, but agy could not be switched back to %s: %v. It is saved in Orca: select it in Settings > AI Provider Accounts > Antigravity", result, previous, cause)
	if backup, err := store.Backup(before, now()); err == nil {
		message += ". A copy of the previous login is in " + backup
	}
	return errors.New(message)
}
