package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	modeProxy = "cliproxyapi"
	modeOrca  = "orca"
	modeAgy   = "agy"
)

func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && file != nil && terminalFD(file.Fd())
}

// selectMode returns the mode chosen by flag, by menu or the script default.
func selectMode(mode string, interactive bool, input io.Reader, prompt io.Writer) (string, error) {
	if mode != "" {
		return mode, nil
	}
	if !interactive {
		return modeProxy, nil
	}

	reader := lineReader(input)
	const menu = `AgyGate

  1. Export CLIProxyAPI credentials as JSON
  2. Add an account to Orca
  3. Sign in to Antigravity CLI (agy)

`
	if _, err := io.WriteString(prompt, menu); err != nil {
		return "", err
	}
	for {
		if _, err := fmt.Fprint(prompt, "Choose a mode [1]: "); err != nil {
			return "", err
		}
		line, err := readLine(reader)
		if err != nil {
			return "", fmt.Errorf("mode selection: %w", err)
		}
		switch strings.ToLower(line) {
		case "", "1", "cpa", modeProxy:
			return modeProxy, nil
		case "2", modeOrca:
			return modeOrca, nil
		case "3", modeAgy:
			return modeAgy, nil
		}
		if _, err := fmt.Fprintln(prompt, "Enter 1, 2, or 3."); err != nil {
			return "", err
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
			return "", errors.New("canceled")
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
	case "y", "yes":
		return true, nil
	}
	return false, nil
}
