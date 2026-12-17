[← Back to README](../README.md)

# Installation

- [Choose a release channel before installing](#choose-a-release-channel-before-installing)
- [Homebrew (macOS / Linux)](#homebrew-macos--linux)
- [Windows](#windows)
- [Install from source (macOS / Linux)](#install-from-source-macos--linux)
- [Download binary (all platforms)](#download-binary-all-platforms)
- [After upgrading](#after-upgrading)
- [Requirements](#requirements)
- [Data-directory filesystem safety](#data-directory-filesystem-safety)
- [Environment Variables](#environment-variables)
- [Windows Config Paths](#windows-config-paths)

---

## Choose a release channel before installing

The latest stable release is the production and security-supported line. Release candidates are prerelease validation and feedback builds, not a universal production recommendation or a guaranteed security-supported channel. See the [Release Policy](./RELEASE-POLICY.md) for channel, upgrade, and rollback guidance.

---

## Homebrew (macOS / Linux)

```bash
brew install InnovationTeamPerformanze/tap/mempfz
```

Upgrade to latest:

```bash
brew update && brew upgrade mempfz
```

> **Migrating from Cask?** If you installed mempfz before v1.0.1, it was distributed as a Cask. Uninstall first, then reinstall:
> ```bash
> brew uninstall --cask mempfz 2>/dev/null; brew install InnovationTeamPerformanze/tap/mempfz
> ```

> **Upgrading a running server?** Replacing the binary does not guarantee that an existing `mempfz serve` process exits or restarts. Follow [After upgrading](#after-upgrading) to restart it and verify the running version. For supervised startup on macOS, see [Using launchd](../DOCS.md#using-launchd-macos).

---

## Windows

**Option A: Install via `go install` (recommended for technical users)**

If you have Go installed, you can compile the binary locally from source, but this does not guarantee protection from antivirus alerts or Windows security-policy blocking.

Go's [Semantic Import Versioning](https://go.dev/ref/mod#major-version-suffixes) rule puts the major version in the module path starting at major version 2, so each major line has its own `go install` path. Pick the line that matches the major version you want:

```powershell
# Current line (v3.x)
go install github.com/InnovationTeamPerformanze/mempfz/cmd/mempfz@latest

# Previous lines, only if you must stay on an older major version
go install github.com/InnovationTeamPerformanze/mempfz/v2/cmd/mempfz@latest
go install github.com/InnovationTeamPerformanze/mempfz/cmd/mempfz@latest
# Binary goes to %GOPATH%\bin\mempfz.exe (typically %USERPROFILE%\go\bin\)
```

The `/v3` command requires `v3.0.0` or a later v3 release. `@latest` selects the latest released version for the requested module path only; it never moves you to another major line.

Ensure `%GOPATH%\bin` (or `%USERPROFILE%\go\bin`) is on your `PATH`.

**Option B: Build from source**

```powershell
git clone https://github.com/InnovationTeamPerformanze/mempfz.git
cd mempfz
go install ./cmd/mempfz
# Binary goes to %GOPATH%\bin\mempfz.exe (typically %USERPROFILE%\go\bin\)
```

> **Want a real version string instead of `dev`?**
>
> `go install` always stamps the binary as `dev`. To get a meaningful version, pick one of these — not both. Running them both leaves two binaries on disk and `mempfz version` keeps reporting `dev` because PATH still resolves to the `go install` build.
>
> **Option B1 — version-stamped `go install` (binary stays on PATH):**
>
> ```powershell
> $v = git describe --tags --always
> go install -ldflags="-X main.version=local-$v" ./cmd/mempfz
> ```
>
> **Option B2 — `go build` and move the result onto PATH:**
>
> ```powershell
> $v = git describe --tags --always
> go build -ldflags="-X main.version=local-$v" -o mempfz.exe ./cmd/mempfz
> Move-Item -Force mempfz.exe "$env:USERPROFILE\go\bin\mempfz.exe"
> ```
>
> After either option, `mempfz version` should print `local-<git-describe>` instead of `dev`.

**Option C: Download the prebuilt binary**

1. Go to [GitHub Releases](https://github.com/InnovationTeamPerformanze/mempfz/releases)
2. Download `mempfz_<version>_windows_amd64.zip` (or `arm64` for ARM devices)
3. Extract `mempfz.exe` to a folder in your `PATH` (e.g. `C:\Users\<you>\bin\`)

```powershell
# Example: extract and add to PATH (PowerShell)
Expand-Archive mempfz_*_windows_amd64.zip -DestinationPath "$env:USERPROFILE\bin"
# Add to PATH permanently (run once):
[Environment]::SetEnvironmentVariable("Path", "$env:USERPROFILE\bin;" + [Environment]::GetEnvironmentVariable("Path", "User"), "User")
```

> **Antivirus false positives on prebuilt binaries**
>
> Windows Defender and other antivirus tools (ESET, Brave's built-in scanner) have flagged some
> mempfz prebuilt releases as malware (`Trojan:Script/Wacatac.H!ml` or similar). This is a
> **heuristic false positive**. The binary is built reproducibly from the public source code
> via GoReleaser and contains no malicious code.
>
> **Why does this happen?** Prebuilt binaries from small open-source projects are unsigned (code
> signing certificates cost hundreds of dollars per year). Many AV engines automatically flag
> unsigned executables from unknown publishers, especially recently compiled Go binaries. The
> same alert has been observed on Claude Code's own MSIX installer, which confirms this is an
> AV heuristic issue, not a code problem.
>
> **Maintainer stance:** We will not pay for a code signing certificate at this time. This is a
> distribution trust problem, not a security problem. The source code is fully auditable.
>
> **Recommended workaround:** Technical Windows users should prefer **Option A (`go install`)** or
> **Option B (build from source)**. Building locally is an option, not a guarantee against
> antivirus alerts or Windows security-policy blocking.

> **Other Windows notes:**
> - Data is stored in `%USERPROFILE%\.mempfz\mempfz.db`
> - Override with `MEMPFZ_DATA_DIR` environment variable
> - All core features work natively: CLI, MCP server, TUI, HTTP API, Git Sync
> - No WSL required for the core binary — it's a native Windows executable

---

## Windows troubleshooting: executable blocked before MCP starts

**Distinguish a missing executable from Windows rejecting an existing one.**
Smart App Control or another security policy can prevent `mempfz.exe` from
starting, including a locally compiled `go install` binary. Building locally is
not a guarantee against security-policy blocking, despite the antivirus guidance
above.

| Observation | What to check |
|-------------|---------------|
| The configured executable does not exist, or the client resolves a different file | Check the exact MCP executable path and the installation location; this is a path-resolution problem. |
| Windows explicitly reports that security policy blocked the existing executable | Treat this as an OS launch rejection, not an MCP protocol or argument error. |
| Git Bash reports `Permission denied` / exit 126, or an MCP client reports `EUNKNOWN: uv_spawn` | These errors alone do not identify Smart App Control; correlate them with the Windows launch error and security-policy evidence. |
| Authenticode status is `NotSigned` | This describes the file's signature, but does not by itself prove which policy blocked it. A signature status alone is not a policy diagnosis. |

Issue #1703 reports Windows 11 Smart App Control enabled, an unsigned
`mempfz.exe`, a PowerShell policy rejection, Git Bash exit 126, and a Claude Code
MCP `EUNKNOWN: uv_spawn` error. These are reported observations, not an
independently reproduced diagnosis for every similar startup failure.

If Windows rejects the executable before it starts, the MCP server cannot begin
its protocol exchange. Reinstalling or changing MCP arguments cannot be assumed
to resolve that rejection. Locally compiled binaries are separate from release
artifacts: signing a distributed release would not sign a local `go install`
build. This guidance does not establish the signing status of current downloads
or identify a signed workaround.

**For a support report, collect only the relevant evidence:**

- Installation route: `go install`, local source build, downloaded release, or installer.
- Exact executable path configured in the MCP client, and whether that file exists.
- Exact error from an already attempted direct launch of that same file, including the shell used; do not substitute only the MCP client's generic error.
- Authenticode signature status for that same file, plus any explicit Windows security-policy message or known Smart App Control state.

Redact personal path components when sharing evidence. Do not disable Smart App
Control, antivirus, or other security controls to troubleshoot this issue. On a
managed device, ask the security administrator to review the rejection under the
organization's policy rather than attempting a bypass.

---

## Install from source (macOS / Linux)

Pick the line that matches the major version you want — the `/vN` suffix exists starting at major version 2 because of Go's [Semantic Import Versioning](https://go.dev/ref/mod#major-version-suffixes) rule:

```bash
# Current line (v3.x)
go install github.com/InnovationTeamPerformanze/mempfz/cmd/mempfz@latest

# Previous lines, only if you must stay on an older major version
go install github.com/InnovationTeamPerformanze/mempfz/v2/cmd/mempfz@latest
go install github.com/InnovationTeamPerformanze/mempfz/cmd/mempfz@latest
# Binary goes to $GOPATH/bin (typically ~/go/bin/)
```

The `/v3` command requires `v3.0.0` or a later v3 release. `@latest` selects the latest released version for the requested module path only; it never moves you to another major line.

Or build from a local clone:

```bash
git clone https://github.com/InnovationTeamPerformanze/mempfz.git
cd mempfz
go install ./cmd/mempfz
```

> **Want a real version string instead of `dev`?**
>
> `go install` always stamps the binary as `dev`. To get a meaningful version, pick one of these — not both. Running them both leaves two binaries on disk and `mempfz version` keeps reporting `dev` because PATH still resolves to the `go install` build.
>
> **Option 1 — version-stamped `go install` (binary stays on PATH):**
>
> ```bash
> go install -ldflags="-X main.version=local-$(git describe --tags --always)" ./cmd/mempfz
> ```
>
> **Option 2 — `go build` and move the result onto PATH:**
>
> ```bash
> go build -ldflags="-X main.version=local-$(git describe --tags --always)" -o mempfz ./cmd/mempfz
> mv mempfz "$(go env GOPATH)/bin/mempfz"
> ```
>
> After either option, `mempfz version` should print `local-<git-describe>` instead of `dev`.

---

## Download binary (all platforms)

Grab the latest release for your platform from [GitHub Releases](https://github.com/InnovationTeamPerformanze/mempfz/releases).

| Platform | File |
|----------|------|
| macOS (Apple Silicon) | `mempfz_<version>_darwin_arm64.tar.gz` |
| macOS (Intel) | `mempfz_<version>_darwin_amd64.tar.gz` |
| Linux (x86_64) | `mempfz_<version>_linux_amd64.tar.gz` |
| Linux (ARM64) | `mempfz_<version>_linux_arm64.tar.gz` |
| Windows (x86_64) | `mempfz_<version>_windows_amd64.zip` |
| Windows (ARM64) | `mempfz_<version>_windows_arm64.zip` |

---

## After upgrading

These steps apply to Homebrew, source installs, and downloaded binaries. Keep the
backup and compatibility checks in the [release policy](./RELEASE-POLICY.md#upgrade-deliberately).

1. Confirm that your supervisor or launcher points to the updated executable.
   `mempfz version` reports the executable selected by your shell; a service may
   use a different absolute path.
2. Restart any already-running `mempfz serve` HTTP server through the supervisor or launcher
   that owns it, keeping the same service account and data-directory configuration.
   Use your configured [systemd service](../DOCS.md#using-systemd-linux),
   [launchd agent](../DOCS.md#using-launchd-macos), or
   [Windows scheduled task](../DOCS.md#using-windows-task-scheduler). For a manually
   started foreground `mempfz serve`, stop that process and start the updated
   executable with the same arguments and environment. Replacing a binary alone
   does not make an older process serve the new code. If a Windows task launches
   a separate child process, confirm that the previous server has actually stopped;
   cycling the task alone may leave that child running.
3. Compare the installed version with the `version` field returned by the HTTP
   server your client actually uses, then validate that integration again.

For a local server using the default port and no additional authentication,
read both versions with:

```sh
mempfz version
curl --fail --silent --show-error http://127.0.0.1:7438/health
```

Use the client's known endpoint, port, and required authentication if configured
differently. For a server on another host, compare against the executable you
upgraded on that host. A successful local response includes `"service":"mempfz"` and a
`"version"` field. The running version should match the release you just installed.
If it differs, check the launcher's executable path and restart the intended
server through its owner. A missing version or `dev` does not confirm which
release is running.

`mempfz cloud status` reporting `Local daemon: running` proves liveness only.
Its `Versions:` line compares the server's reported semantic release version
with the installed CLI and prints `Restart pending` when both are known and
differ. `mempfz ps` shows the same comparison for its identity-confirmed daemon.
Missing, malformed or development versions are `unknown`; build metadata is
ignored. This comparison does not authenticate a listener or restart anything.
Use the intended server's existing supervisor; `mempfz restart` manages only
the pidfile-tracked daemon. Successful local CLI, doctor, or direct-store MCP
operations do not confirm the version of a separate HTTP server.

---

## Requirements

- **Go 1.26+** to build from source (not needed if installing via Homebrew or downloading a binary)
- That's it. No runtime dependencies.

The binary includes SQLite (via [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) — pure Go, no CGO). Works natively on **macOS**, **Linux**, and **Windows** (x86_64 and ARM64).

---

## Data-directory filesystem safety

MemPFZ uses persistent SQLite WAL and rejects known NFS and SMB/CIFS data directories before changing the SQLite files. Use a local disk for `MEMPFZ_DATA_DIR`; an unknown filesystem remains compatible but is not proven local.

For local stores, MemPFZ sets SQLite's journal size limit to 64 MiB. SQLite
reclaims excess WAL space when it can safely reuse the file or close the last
connection. Active readers and writers can still retain more than 64 MiB while
they need those frames. MemPFZ keeps the WAL and shared-memory sidecar files.

If startup rejects a network data directory, stop **all** MemPFZ processes. Copy the complete `mempfz.db`, `mempfz.db-wal`, and `mempfz.db-shm` triplet to local storage, set `MEMPFZ_DATA_DIR` to the absolute path of that local directory (relative paths are rejected), then start MemPFZ and run `mempfz doctor`. Check SQLite integrity with the command for your shell:

```bash
# POSIX shell or Git Bash
sqlite3 "$MEMPFZ_DATA_DIR/mempfz.db" "PRAGMA integrity_check;"
```

```powershell
# PowerShell
sqlite3 (Join-Path $env:MEMPFZ_DATA_DIR 'mempfz.db') 'PRAGMA integrity_check;'
```

MemPFZ does not auto-repair, quarantine, checkpoint, or use rollback journaling as a fallback.

---

## Environment Variables

| Variable | Description | Default |
|---|---|---|
| `MEMPFZ_DATA_DIR` | MemPFZ CLI data directory. Empty or whitespace-only values use the platform default; nonblank values are used as provided. | `~/.mempfz` (Windows: `%USERPROFILE%\.mempfz`) |
| `MEMPFZ_PORT` | HTTP server port. Use an unsigned decimal value from `1` through `65535`; invalid values fall back to `7438` in `mempfz serve` and Claude Bash hooks. | `7438` |
| `MEMPFZ_SOCKET` | POSIX-only Unix-domain socket path. Run `mempfz serve --socket /path/to/mempfz.sock` (or set `MEMPFZ_SOCKET`) to listen exclusively on the socket; do not combine it with an explicit TCP port. Claude Bash hooks use the same socket when the variable is exported and warn on stderr if socket transport cannot preserve memory capture. PowerShell remains TCP-only. | (unset) |
| `MEMPFZ_STARTUP_PHASES` | Set to `1` to report startup phases on stderr during a shared foreground TCP serve. | (unset) |

### Diagnose a slow local server start

Set `MEMPFZ_STARTUP_PHASES=1` for a planned foreground `mempfz serve` startup.
Each `MEMPFZ_STARTUP_PHASE v1` line contains elapsed milliseconds and a fixed
phase label. If the early listener is allocated, the trace separates advisory
lock admission, SQLite connection setup and migration work. A
`*-retrying` marker records an advisory lock attempt that needs another try.
On Windows this indicates a lock conflict. A
`sqlite-*-lock-result` marker records a lock error returned by SQLite. SQLite
can resolve a lock wait inside the driver, so a long phase can have no lock
marker. `http-dispatch` marks handoff to the server loop. Use `GET /health`
to measure when the server becomes ready.

When reporting an incident, share the lines starting with
`MEMPFZ_STARTUP_PHASE v1`. These contain only elapsed time and fixed labels.

---

## Windows Config Paths

When using `mempfz setup`, config files are written to platform-appropriate locations:

| Agent | macOS / Linux | Windows |
|-------|---------------|---------|
| OpenCode | `~/.config/opencode/` | `%APPDATA%\opencode\` |
| Gemini CLI | `~/.gemini/` | `%APPDATA%\gemini\` |
| Codex | `$CODEX_HOME/` when absolute, else `~/.codex/` | `%CODEX_HOME%\` when absolute, else `%USERPROFILE%\.codex\` |
| Claude Code | Managed by `claude` CLI | Managed by `claude` CLI |
| Antigravity CLI | `~/.gemini/config/mcp_config.json` + `~/.gemini/GEMINI.md` | `%APPDATA%\gemini\config\mcp_config.json` + `%APPDATA%\gemini\GEMINI.md` |
| Windsurf | `~/.codeium/windsurf/mcp_config.json` + `.../memories/global_rules.md` | `%USERPROFILE%\.codeium\windsurf\...` |
| Qwen Code | `~/.qwen/settings.json` + `~/.qwen/QWEN.md` | `%USERPROFILE%\.qwen\...` |
| Kiro | `~/.kiro/settings/mcp.json` + `~/.kiro/steering/mempfz.md` | `%USERPROFILE%\.kiro\...` |
| Cursor | `~/.cursor/mcp.json` + `~/.cursor/rules/mempfz.mdc` | `%USERPROFILE%\.cursor\...` |
| VS Code Copilot | `~/.config/Code/User/mcp.json` + `.../prompts/mempfz.instructions.md` (macOS: `~/Library/Application Support/Code/User/`) | `%APPDATA%\Code\User\...` |
| Kilo Code | `~/.config/kilo/opencode.json` + `~/.config/kilo/AGENTS.md` | `%USERPROFILE%\.config\kilo\...` |
| Kimi Code | `~/.kimi-code/mcp.json` + `~/.kimi-code/AGENTS.md` | `%USERPROFILE%\.kimi-code\...` |
| CommandCode | `~/.commandcode/mcp.json` + `~/.commandcode/AGENTS.md` | `%USERPROFILE%\.commandcode\mcp.json` + `%USERPROFILE%\.commandcode\AGENTS.md` |
| Data directory | `~/.mempfz/` | `%USERPROFILE%\.mempfz\` |
