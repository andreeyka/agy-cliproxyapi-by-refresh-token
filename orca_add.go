package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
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
func addToOrca(refreshToken string, stdin io.Reader, stderr io.Writer, client *Client, now func() time.Time) error {
	orca, err := connectOrca()
	if err != nil {
		return err
	}
	accounts, err := orca.antigravityAccounts()
	if err != nil {
		return err
	}
	if accounts.AgyInstalled != nil && !*accounts.AgyInstalled {
		return errors.New("Orca does not see the Antigravity CLI (agy) on this computer. Install agy and try again")
	}
	store, err := currentAgyStore()
	if err != nil {
		return err
	}
	before, err := store.inspect()
	if err != nil {
		return err
	}
	if err := sameAgyLogin(before, accounts.current(), false); err != nil {
		return err
	}

	refreshToken, err = readRefreshToken(refreshToken, stdin)
	if err != nil {
		return err
	}
	login, err := client.login(context.Background(), refreshToken, now)
	if err != nil {
		return err
	}
	if accounts.has(login.email) {
		_, err := fmt.Fprintf(stderr, "%s is already saved in Orca. Nothing changed.\n", login.email)
		return err
	}
	data, err := marshalCredential(login.agyCredential())
	if err != nil {
		return err
	}

	previous := "signed out"
	previousID := ""
	if before.exists {
		if _, err := io.WriteString(stderr, agyRunningWarning(login.email)); err != nil {
			return err
		}
		// The current login goes into Orca first, so it can never be lost.
		saved, err := orca.saveCurrentAgyLogin()
		if err != nil {
			return fmt.Errorf("save the current agy account in Orca (nothing was changed): %w", err)
		}
		previous = saved.current()
		previousID = saved.id(previous)
		if previous == "" || previousID == "" {
			return errors.New("Orca did not confirm saving the current agy account. Nothing was changed")
		}
		latest, err := store.inspect()
		if err != nil {
			return err
		}
		// Orca may rewrite the login it saves; it must still be the same account.
		if !latest.exists || !bytes.Equal(latest.data, before.data) &&
			(loginEmail(before.data) == "" || !strings.EqualFold(loginEmail(latest.data), loginEmail(before.data))) {
			return errAgyLoginChanged
		}
		before = latest
		if err := sameAgyLogin(latest, previous, true); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stderr, "Saved the current agy account %s in Orca.\n", previous); err != nil {
			return err
		}
	}

	if err := store.install(before, data); err != nil {
		return err
	}
	saved, saveErr := orca.saveCurrentAgyLogin()
	if saveErr == nil && (!strings.EqualFold(saved.current(), login.email) || !saved.has(login.email)) {
		saveErr = errors.New("Orca saved a different account than the one just installed")
	}
	if saveErr == nil && !before.exists {
		// agy had no login, so the new account simply stays signed in.
		_, err = fmt.Fprintf(stderr, "Added %s to Orca. agy had no login and is now signed in to it.\n", login.email)
		return err
	}
	if err := switchBack(orca, store, before, previousID, previous, login.email); err != nil {
		return restoreFailed(store, before, previous, err, saveErr == nil, stderr, now)
	}
	if saveErr != nil {
		return fmt.Errorf("add %s to Orca (agy was restored to %s): %w", login.email, previous, saveErr)
	}
	_, err = fmt.Fprintf(stderr, "Added %s to Orca. agy is back on its previous login (%s).\n", login.email, previous)
	return err
}

// sameAgyLogin refuses when Orca sees another agy login than this process,
// for example from an SSH session into a computer whose Orca uses the keychain.
// Orca's list may omit a login it could not read without a keychain prompt,
// so a missing current account counts only once Orca has actually saved it.
func sameAgyLogin(state agyState, orcaCurrent string, saved bool) error {
	mine := ""
	if state.exists {
		mine = loginEmail(state.data)
	}
	switch {
	case !state.exists && orcaCurrent == "",
		state.exists && orcaCurrent == "" && !saved,
		state.exists && (mine == "" || strings.EqualFold(mine, orcaCurrent)):
		return nil
	}
	if orcaCurrent == "" {
		orcaCurrent = "no login"
	}
	if !state.exists {
		mine = "no login"
	}
	return fmt.Errorf("Orca sees %s in agy, but this terminal sees %s. Run the command in the same environment as Orca (not over SSH or in WSL for desktop Orca). Nothing was changed", orcaCurrent, mine)
}

// switchBack returns agy to the previous account through Orca's own account
// switch, so Orca also records it as the current account. Running sessions are
// kept. Writing the previous login directly is the fallback.
func switchBack(orca *orcaRuntime, store agyStore, before agyState, previousID, previous, email string) error {
	isPrevious := func() bool {
		current, err := store.inspect()
		if err != nil || !current.exists {
			return false
		}
		if mine := loginEmail(current.data); mine != "" {
			return strings.EqualFold(mine, previous)
		}
		return bytes.Equal(current.data, before.data)
	}
	if _, err := orca.selectAntigravityAccount(previousID); err == nil && isPrevious() {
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
func restoreAgyLogin(store agyStore, before agyState, email string) error {
	current, err := store.inspect()
	if err != nil {
		return err
	}
	if !current.exists || !strings.EqualFold(loginEmail(current.data), email) {
		return errAgyLoginChanged
	}
	if before.exists {
		return store.install(current, before.data)
	}
	return store.remove(current)
}

func restoreFailed(store agyStore, before agyState, previous string, cause error, added bool, stderr io.Writer, now func() time.Time) error {
	result := "The new account was not added to Orca"
	if added {
		result = "The new account was added to Orca"
	}
	if !before.exists {
		return fmt.Errorf("%s, but agy could not be signed out again: %w", result, cause)
	}
	message := fmt.Sprintf("%s, but agy could not be switched back to %s: %v. It is saved in Orca: select it in Settings > AI Provider Accounts > Antigravity", result, previous, cause)
	if backup, err := store.backup(before, func() string { return now().UTC().Format("20060102T150405Z") }); err == nil {
		message += ". A copy of the previous login is in " + backup
	}
	return errors.New(message)
}
