# AgyGate

[![Latest release][version-badge]](https://github.com/andreeyka/agygate/releases/latest) [![Build status][build-badge]](https://github.com/andreeyka/agygate/actions/workflows/ci.yml?query=branch%3Amain) [![License][license-badge]](LICENSE) [![Homebrew Tap][homebrew-badge]](https://github.com/andreeyka/homebrew-tap) [![Scoop Bucket][scoop-badge]](https://github.com/andreeyka/scoop-bucket)

[version-badge]: https://img.shields.io/github/v/release/andreeyka/agygate?style=flat&logo=github&logoColor=white&label=version&color=2563eb
[build-badge]: https://img.shields.io/github/actions/workflow/status/andreeyka/agygate/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=build
[license-badge]: https://img.shields.io/github/license/andreeyka/agygate?style=flat&logo=opensourceinitiative&logoColor=white&color=7c3aed
[homebrew-badge]: https://img.shields.io/badge/Homebrew-tap-d97706?style=flat&logo=homebrew&logoColor=white
[scoop-badge]: https://img.shields.io/badge/Scoop-bucket-0078d4?style=flat&logo=data:image/svg%2Bxml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCAyNCAyNCI+PHBhdGggZmlsbD0id2hpdGUiIGQ9Ik0yIDJoOXY5SDJ6bTExIDBoOXY5aC05ek0yIDEzaDl2OUgyem0xMSAwaDl2OWgtOXoiLz48L3N2Zz4=

Use an Antigravity refresh token to export credentials for CLIProxyAPI, add an account to Orca, or sign in to Antigravity CLI (`agy`).

| Command | Result |
| --- | --- |
| `agygate --cpa` | Writes `antigravity-<email>.json` in the current directory. |
| `agygate --orca` | Saves the account in Orca and restores the previous `agy` account. If `agy` was signed out, the new account stays active. |
| `agygate --agy` | Signs in to `agy` and backs up any login it replaces. |

## Install

### Homebrew on macOS and Linux

```sh
brew install andreeyka/tap/agygate
```

### Scoop on Windows

```powershell
scoop bucket add andreeyka https://github.com/andreeyka/scoop-bucket
scoop install andreeyka/agygate
```

### Go

With Go 1.22 or later, install the latest stable release and make sure the Go binary directory is on your `PATH`.

```sh
go install github.com/andreeyka/agygate@latest
```

### Direct downloads and Linux packages

Download the archive for your system from [GitHub Releases](https://github.com/andreeyka/agygate/releases/latest). Verify its SHA-256 digest against `SHA256SUMS`, then extract `agygate` or `agygate.exe` into a directory on your `PATH`. Archives support macOS and Linux (amd64 and arm64) and Windows (amd64).

Releases after v0.3.0 also include DEB and RPM packages for Linux. Download the matching package and run the appropriate command from the download directory, replacing the filename with the one you downloaded.

```sh
sudo apt install ./agygate-vVERSION-linux-amd64.deb
sudo dnf install ./agygate-vVERSION-linux-amd64.rpm
```

Run `agygate --help` to check the installation. Builds after v0.3.0 also support `agygate --version`.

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

### Packaging

Install GoReleaser v2 (CI uses v2.20.6). Run `make snapshot` or `make release` to build locally without publishing. Both commands replace the contents of `dist/release/`. On Linux amd64 with Bash, jq, Python 3 and dpkg installed, `make verify-packages` also checks the archive names, checksums, Debian package contents, and version output.

A push of a `v*` tag triggers publication through GoReleaser. A release contains five archives, two DEB packages, two RPM packages, and `SHA256SUMS`. Keep the archive names stable because the package managers use them to locate downloads.

The [Homebrew tap](https://github.com/andreeyka/homebrew-tap) and [Scoop bucket](https://github.com/andreeyka/scoop-bucket) check for stable releases hourly. Each repository verifies its own downloads and updates its catalog with its own GitHub Actions token. To refresh immediately, run the AgyGate workflow in that repository.

## License

AgyGate is available under the [MIT License](LICENSE). Bundled dependencies retain their [original licenses](THIRD_PARTY_NOTICES).
