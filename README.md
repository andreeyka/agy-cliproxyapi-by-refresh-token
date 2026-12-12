# AgyGate

Use an Antigravity refresh token to export credentials for CLIProxyAPI, add an account to Orca, or sign in to Antigravity CLI (`agy`).

| Command | Result |
| --- | --- |
| `agygate --cpa` | Writes `antigravity-<email>.json` in the current directory. |
| `agygate --orca` | Saves the account in Orca and restores the previous `agy` account. If `agy` was signed out, the new account stays active. |
| `agygate --agy` | Signs in to `agy` and backs up any login it replaces. |

## Install

With Go 1.22 or later, install the current version from `main` and check that the Go binary directory is on your `PATH`.

```sh
go install github.com/andreeyka/agygate@main
agygate --help
```

[GitHub Releases](https://github.com/andreeyka/agygate/releases) include archives for macOS and Linux (arm64 and amd64) and Windows (amd64). Releases through v0.2.1 use the previous executable name. Use the command above for the renamed CLI.

## Quick start

You need a Google refresh token issued for Antigravity. In Bash, read it without displaying it or recording its value in shell history. Then choose an action from the menu.

```bash
read -rsp 'Antigravity refresh token: ' ANTIGRAVITY_REFRESH_TOKEN
echo
export ANTIGRAVITY_REFRESH_TOKEN
agygate
unset ANTIGRAVITY_REFRESH_TOKEN
```

Press **Enter** for CLIProxyAPI, **2** for Orca, or **3** for Antigravity CLI. To skip the menu, specify one mode explicitly.

> **Keep credentials private.** Exported JSON, backups, and `--stdout` output contain tokens. Keep them out of logs, shell history, and version control.

## Use in scripts

AgyGate reads the first nonempty token from `-t` / `--refresh-token`, then `ANTIGRAVITY_REFRESH_TOKEN`, then redirected standard input. Prefer stdin or the environment. Command-line arguments can appear in process listings.

```sh
# Read from a private file when ANTIGRAVITY_REFRESH_TOKEN is unset.
agygate --cpa --output auth.json < token.txt

# Use the environment variable and write only JSON to stdout.
agygate --cpa --stdout | jq -r '.email'
```

Without an explicit mode, redirecting any standard stream or specifying `--output` or `--stdout` selects `--cpa`. Prompts, status messages, and errors go to stderr. AgyGate exits with status `0` on success and `1` on error or cancellation.

### Export CLIProxyAPI credentials

Use `-o FILE` or `--output FILE` to choose a path in your CLIProxyAPI `auth-dir`. Use `--stdout` to skip file creation. The two options are mutually exclusive.

AgyGate gets the account email from Google UserInfo and resolves the project ID through Cloud Code. It calls `onboardUser` if `loadCodeAssist` returns no project. The exported JSON includes the tokens, expiry information, email, and project ID.

Existing files require `--force`. The active `agy` login is protected even with `--force`. Use `--agy` to change it.

### Add an account to Orca

Start Orca and run `agygate --orca` in the same environment. For desktop Orca, use a local terminal. For a remote Orca server, run the command on that server. Both must see the same `agy` login.

AgyGate skips accounts already saved in Orca. Otherwise, it saves the current account, briefly switches `agy` to the new account so Orca can save it, then switches back. Existing sessions keep running. **Wait for the command to finish before starting new sessions**, as they may pick up the temporary account.

If saving fails, AgyGate attempts to restore the previous state. If it cannot switch back, select the saved account in **Settings → AI Provider Accounts → Antigravity**. This mode accepts neither output options nor `--force`.

### Sign in to Antigravity CLI

Run `agygate --agy` to update only the `agy` login. AgyGate asks before replacing it. Press **Enter** to cancel. In scripts, use `--force` to authorize replacement. AgyGate still backs up the old login.

AgyGate follows the storage settings used by `agy`. It uses the system keyring where available or `~/.gemini/antigravity-cli/antigravity-oauth-token` for file-based logins, including SSH and WSL sessions. Backups are saved beside the token file as `antigravity-oauth-token.backup-<UTC timestamp>`. On Linux and macOS, credential files are created with permissions `0600`.

## Troubleshooting

| Message | What to do |
| --- | --- |
| `invalid_grant` | Google rejected the refresh token. Sign in to Antigravity again to obtain a fresh token. |
| Missing `project_id` | Cloud Code did not return a project. Check the account's access to Antigravity. |
| The `agy` login changed | Check which account is active and retry after other sign-in operations finish. |
| Orca is unavailable | Start Orca and confirm that your terminal and Orca use the same host and user account. |

## Development

```sh
git clone https://github.com/andreeyka/agygate.git
cd agygate
make build
./dist/agygate --help
go vet ./...
make test
```

The root command delegates to `internal/cli`. The other internal packages handle Google OAuth and Cloud Code (`antigravity`), credential formats and storage (`credentials`), and communication with the local Orca runtime (`orca`). Tests use local test servers and mock credentials.

`make release` builds all five targets under `dist/<os>-<arch>/` locally. Pushing a `v*` tag runs the GitHub Actions release workflow, which tests the code, packages the binaries, and publishes the archives with `SHA256SUMS`.
