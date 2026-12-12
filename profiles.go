package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	formatProxy = "cliproxyapi"
	formatOrca  = "orca"
	actionAgy   = "agy"
)

// agy stores consumer logins in this form.
type agyLogin struct {
	AuthMethod   string   `json:"auth_method"`
	IDTokenEmail string   `json:"id_token_email"`
	IDToken      string   `json:"id_token,omitempty"`
	Token        agyToken `json:"token"`
}

type agyToken struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	RefreshToken string `json:"refresh_token"`
	Expiry       string `json:"expiry"`
	ExpiresIn    int64  `json:"expires_in"`
}

func (login googleLogin) agyCredential() agyLogin {
	tokenType := login.token.TokenType
	if tokenType == "" {
		tokenType = "Bearer"
	}
	return agyLogin{
		AuthMethod:   "consumer",
		IDTokenEmail: login.email,
		IDToken:      login.token.IDToken,
		Token: agyToken{
			AccessToken:  login.token.AccessToken,
			TokenType:    tokenType,
			RefreshToken: login.token.RefreshToken,
			Expiry:       login.expiry(),
			ExpiresIn:    login.token.ExpiresIn,
		},
	}
}

func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && file != nil && terminalFD(file.Fd())
}

// selectFormat returns the mode chosen by flag, by menu or the script default.
func selectFormat(mode string, interactive bool, input io.Reader, prompt io.Writer) (string, error) {
	if mode != "" {
		return mode, nil
	}
	if !interactive {
		return formatProxy, nil
	}

	reader := lineReader(input)
	for {
		if _, err := fmt.Fprint(prompt, "Что создать?\n  1. JSON для CLIProxyAPI\n  2. Добавить аккаунт в Orca (текущий вход agy не изменится)\n  3. Установить вход прямо в Antigravity CLI (agy)\nВыбор [1]: "); err != nil {
			return "", err
		}
		line, err := readLine(reader)
		if err != nil {
			return "", fmt.Errorf("format selection: %w", err)
		}
		switch strings.ToLower(line) {
		case "", "1", formatProxy:
			return formatProxy, nil
		case "2", formatOrca:
			return formatOrca, nil
		case "3", actionAgy:
			return actionAgy, nil
		}
	}
}

// lineReader lets the menu and a later confirmation share buffered input.
func lineReader(input io.Reader) *bufio.Reader {
	if reader, ok := input.(*bufio.Reader); ok {
		return reader
	}
	return bufio.NewReader(input)
}

func readLine(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
		if errors.Is(err, io.EOF) {
			return "", errors.New("cancelled")
		}
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func confirm(reader *bufio.Reader, prompt io.Writer, question string) (bool, error) {
	if _, err := fmt.Fprint(prompt, question+" [y/N]: "); err != nil {
		return false, err
	}
	line, err := readLine(reader)
	if err != nil {
		return false, err
	}
	switch strings.ToLower(line) {
	case "y", "yes", "д", "да":
		return true, nil
	}
	return false, nil
}
