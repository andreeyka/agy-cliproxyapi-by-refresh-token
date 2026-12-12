// Package cli parses AgyGate options and runs the selected command.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/andreeyka/agygate/internal/antigravity"
	"github.com/andreeyka/agygate/internal/credentials"
)

// GoReleaser sets version at link time. go install records the module version.
var version string

func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}

// Run executes AgyGate with the supplied arguments and streams.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	return run(args, stdin, stdout, stderr, antigravity.NewClient(), time.Now)
}

const usage = `AgyGate uses an Antigravity refresh token to set up account access.

Usage:
  agygate [--cpa | --orca | --agy] [options]

Modes:
  --cpa                     Export CLIProxyAPI credentials as JSON.
  --orca                    Add an account to Orca and restore the previous
                            agy account. If agy was signed out, the new
                            account stays active.
  --agy                     Sign in to Antigravity CLI (agy).

Without a mode, AgyGate shows a menu in a terminal. Redirecting input or
output, using --output, or using --stdout selects --cpa by default.

Options:
  -t, --refresh-token TOKEN  Pass a token directly (visible in process lists).
  -o, --output FILE          Write JSON to FILE (--cpa only).
                             Default: ./antigravity-<email>.json
      --stdout               Write JSON to stdout (--cpa only, no --output).
      --force                Overwrite a file (--cpa) or replace the current
                             login without prompting (--agy, backup included).
      --version              Show the version and exit.
  -h, --help                 Show this help and exit.

Token sources, in order of precedence:
  --refresh-token, ANTIGRAVITY_REFRESH_TOKEN, stdin

Examples:
  agygate --cpa -o auth.json
  agygate --orca
  agygate --agy
  agygate --cpa -o auth.json < token.txt
`

var errMissingToken = errors.New("missing refresh token. Set ANTIGRAVITY_REFRESH_TOKEN or pipe a token to stdin")

func readRefreshToken(input string, stdin io.Reader) (string, error) {
	refreshToken := strings.TrimSpace(input)
	if refreshToken == "" {
		refreshToken = strings.TrimSpace(os.Getenv("ANTIGRAVITY_REFRESH_TOKEN"))
	}
	if refreshToken == "" {
		if stdin == nil || isTerminal(stdin) {
			return "", errMissingToken
		}
		data, err := io.ReadAll(stdin)
		if err != nil {
			return "", fmt.Errorf("read refresh token from stdin: %w", err)
		}
		refreshToken = strings.TrimSpace(string(data))
		if refreshToken == "" {
			return "", errMissingToken
		}
	}
	return refreshToken, nil
}

type command struct {
	client         *antigravity.Client
	now            func() time.Time
	stdout, stderr io.Writer
	token          string
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, client *antigravity.Client, now func() time.Time) error {
	flags := flag.NewFlagSet("agygate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}
	showVersion := flags.Bool("version", false, "")
	var refreshToken string
	var output string
	var printStdout bool
	var force bool
	var cpa bool
	var orca bool
	var agy bool
	flags.StringVar(&refreshToken, "refresh-token", "", "")
	flags.StringVar(&refreshToken, "t", "", "")
	flags.StringVar(&output, "output", "", "")
	flags.StringVar(&output, "o", "", "")
	flags.BoolVar(&printStdout, "stdout", false, "")
	flags.BoolVar(&force, "force", false, "")
	flags.BoolVar(&cpa, "cpa", false, "")
	flags.BoolVar(&orca, "orca", false, "")
	flags.BoolVar(&agy, "agy", false, "")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err := io.WriteString(stdout, usage)
			return err
		}
		return fmt.Errorf("%w\nRun 'agygate --help' for usage.", err)
	}
	if *showVersion {
		_, err := fmt.Fprintln(stdout, "AgyGate", buildVersion())
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional argument. Run 'agygate --help' for usage.")
	}
	mode := ""
	for _, chosen := range []struct {
		set  bool
		name string
	}{{cpa, modeProxy}, {orca, modeOrca}, {agy, modeAgy}} {
		if chosen.set {
			if mode != "" {
				return errors.New("choose only one mode: --cpa, --orca, or --agy")
			}
			mode = chosen.name
		}
	}
	if mode == modeOrca && (printStdout || output != "" || force) {
		return errors.New("--stdout, --output, and --force are not used with --orca")
	}
	if mode == modeAgy && (printStdout || output != "") {
		return errors.New("--agy does not support --stdout or --output. Use --cpa to export JSON")
	}
	if printStdout && output != "" {
		return errors.New("--stdout and --output cannot be used together")
	}
	if output != "" && credentials.IsAgyTokenFile(output) {
		return errors.New("the agy login file is reserved. Use --agy to sign in")
	}
	// Resolve the token before buffering terminal input for menu choices.
	token, err := readRefreshToken(refreshToken, stdin)
	if err != nil {
		return err
	}
	cmd := command{client: client, now: now, stdout: stdout, stderr: stderr, token: token}
	interactive := isTerminal(stdin) && isTerminal(stderr)
	if interactive {
		stdin = lineReader(stdin)
	}
	showMenu := !printStdout && output == "" && interactive && isTerminal(stdout)
	mode, err = selectMode(mode, showMenu, stdin, stderr)
	if err != nil {
		return err
	}
	switch mode {
	case modeAgy:
		return cmd.installAgy(force, interactive, stdin)
	case modeOrca:
		if force {
			return errors.New("--force is not used with --orca")
		}
		return cmd.addToOrca()
	default:
		return cmd.exportProxy(output, printStdout, force)
	}
}
