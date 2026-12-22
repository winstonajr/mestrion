# Mestrion

[English](README.md) | [Português](README.pt-BR.md)

[![Go Version](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat-square&logo=go)](https://golang.org)
[![Protocol: ACP](https://img.shields.io/badge/protocol-ACP-blue?style=flat-square)](https://agentclientprotocol.com)
[![CI](https://github.com/winstonajr/mestrion/actions/workflows/ci.yml/badge.svg)](https://github.com/winstonajr/mestrion/actions/workflows/ci.yml)
[![Coverage checks](https://img.shields.io/github/actions/workflow/status/winstonajr/mestrion/ci.yml?branch=develop&label=coverage%20checks)](https://github.com/winstonajr/mestrion/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/winstonajr/mestrion)](https://github.com/winstonajr/mestrion/releases)
[![Downloads](https://img.shields.io/github/downloads/winstonajr/mestrion/total)](https://github.com/winstonajr/mestrion/releases)
[![Go Report Card](https://goreportcard.com/badge/github.com/winstonajr/mestrion)](https://goreportcard.com/report/github.com/winstonajr/mestrion)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

**Move your AI coding agents to a new machine with one command.**

## Why Mestrion?

Switching computers can mean losing the session history, skills, settings, and MCP connections built up in Claude Code, Codex, Gemini, OpenCode, Copilot, Cursor, and Cline.
Copying each agent's data by hand is easy to get wrong and can carry credentials you did not intend to move.
Mestrion collects supported agent state into a versioned archive, excludes authentication by default, and validates paths when restoring.

## Quick start

```bash
curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh
msn bk
msn rs mestrion-backup-YYYYMMDD-HHMMSS.tar.gz
```

The short commands are aliases: `msn bk` is `mestrion backup`, and `msn rs` is `mestrion restore`. The installer verifies SHA-256 and skips the `msn` symlink if that command already exists on `PATH`. To move a backup to another machine in one step, run `mestrion migrate user@host`; it checks the remote destination with a dry run, asks for confirmation, and restores over SSH. You can also stream directly with `mestrion backup -o - | mestrion restore -`.

## Setup

Mestrion drives the agents through their ACP adapters. Install the requirements for the agents you use:

- **Claude Code**: `npm install -g @agentclientprotocol/claude-agent-acp`, then `claude-agent-acp --cli auth login`
- **Codex**: `npm install -g @agentclientprotocol/codex-acp`, then `codex login`
- **Gemini (Antigravity CLI)**: `curl -fsSL https://antigravity.google/cli/install.sh | bash`, then `agy login`
- **OpenCode**: `curl -fsSL https://opencode.ai/v2/install | bash`, then `opencode auth login`
- **GitHub Copilot**: `curl -fsSL https://gh.io/copilot-install | bash`, then `copilot login`
- **Cursor**: `curl https://cursor.com/install -fsS | bash`, then `agent login`
- **Cline**: `npm install -g cline`, then `cline auth`

Run `mestrion doctor` to see which adapters are installed and what is missing. `mestrion setup` (or `mestrion doctor --fix`) offers to run the missing install commands after confirmation; use `--yes` to confirm without prompting. Optional: install the `sqlite3` CLI for consistent online snapshots of OpenCode and Codex databases during backup.

Per-agent guides cover archived paths, authentication, and known limitations: [Claude Code](docs/agents/claude.md), [Codex](docs/agents/codex.md), [Gemini/Antigravity](docs/agents/gemini.md), [OpenCode](docs/agents/opencode.md), [GitHub Copilot](docs/agents/copilot.md), [Cursor](docs/agents/cursor.md), and [Cline](docs/agents/cline.md). See [troubleshooting](docs/troubleshooting.md) for launch, restore, and update failures.

Restore only selected agents with `mestrion restore --agents claude,codex <archive>`; shared skills are included automatically. Without `--agents`, restore continues to include everything in the archive. Run `mestrion verify <archive>` to validate structure, manifest totals, and per-file SHA-256 hashes without extracting.

To add another ACP-compatible agent, define a custom profile in `~/.config/mestrion/agents.yaml`. See the [custom agent guide](docs/custom-agents.md).
![Automated backup and restore demo](docs/media/demo-backup.gif)

## What it does

- **Portable backup and restore:** archives configuration, skills, MCP setup, and session history for supported agents.
- **Safer migration:** excludes credentials by default, snapshots supported SQLite databases, scrubs OpenCode credential tables, validates archive paths and symlinks, and refuses overwrites unless `--force` or `--merge` is chosen; `--backup-existing` preserves replaced files in a timestamped backup directory.
- **Session search and export:** `mestrion sessions list`, `search`, and `export` read Claude Code and Codex transcripts locally or from an archive without modifying them; see [sessions](docs/sessions.md).
- **One interface for seven ACP agents:** Claude Code, Codex, Gemini/Antigravity, OpenCode, GitHub Copilot, Cursor, and Cline.
- **Skills and presets:** discovers agent skill roots and reuses selected skills with presets.

### Why not just use tar, rsync, or dotfiles?

Those tools are useful and flexible. Mestrion's difference is applying agent-aware handling without requiring you to maintain custom copy rules.

| Concern | Mestrion | Manual tar/rsync/dotfiles |
|---|---|---|
| SQLite session databases | Uses SQLite online snapshot when `sqlite3` is available | Requires a custom snapshot rule for a consistent live copy |
| Credentials | Excluded by default; supported OpenCode database secrets are scrubbed | Depends on the files and exclusions you configure |
| Symlinks | Checks archived targets and rejects unsafe restore paths | Safety depends on command options and your rules |
| Archive contents | Versioned manifest lists agent/file counts and bytes | No shared manifest unless you create one |
| Selective agent state | Agent-specific inclusion and exclusion rules | Must be maintained manually |

### Terminal interface

The Bubble Tea TUI provides a shared ACP session, model and mode selection, skills, a command palette, session resume, permission prompts, and usage status. Switch agents at runtime with `Ctrl+G` or `/agent`; the active agent, model, and mode stay visible. A new session starts on the selected agent, and optional context transfer is off by default and previewed before sending.

![Mestrion terminal UI demo at a medium terminal size](docs/media/demo-tui.gif)

![Mestrion terminal UI demo at a compact terminal size](docs/media/demo-tui-compact.gif)

Demo sources and generated GIFs live in [`docs/media/`](docs/media/).

## Cheat sheet

| Task | Short form | Full form |
|---|---|---|
| Backup | `msn bk` | `mestrion backup` |
| Restore | `msn rs <archive>` | `mestrion restore <archive>` |
| Verify archive | `msn verify <archive>` | `mestrion verify <archive>` |
| List sessions | — | `mestrion sessions list` |
| Export a session | — | `mestrion sessions export <id>` |
| Migrate to a host | — | `mestrion migrate user@host` |
| Agent diagnostics | `msn doctor --acp` | `mestrion doctor --acp` |
| Claude Code | `msn cc` | `mestrion --agent claude` |
| Codex | `msn cx` | `mestrion --agent codex` |
| Gemini | `msn gm` | `mestrion --agent gemini` |
| OpenCode | `msn oc` | `mestrion --agent opencode` |
| Copilot | `msn cp` | `mestrion --agent copilot` |
| Cursor | `msn --agent cursor` | `mestrion --agent cursor` |
| Cline | `msn --agent cline` | `mestrion --agent cline` |

Common TUI keys: `Ctrl+R` resume a session, `Ctrl+N` new session, `Ctrl+K` command palette, `Ctrl+G` switch agent, `Ctrl+L` models, `Ctrl+S` skills, `Shift+Tab` cycle mode, `Esc` cancel/close. See the [complete keybinding reference](docs/keybindings.md).

## Language

English is the default. Choose Brazilian Portuguese with `--lang pt-BR` or `MESTRION_LANG=pt-BR`, or Spanish with `--lang es` or `MESTRION_LANG=es`; the system locale is also detected. `--lang` takes precedence.

## Install

The one-line installer supports Linux, macOS, and WSL:

```bash
curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh
```

It installs `mestrion` and, when available, the short `msn` alias under `~/.local/bin` (or `/usr/local/bin` as root). See [releases](https://github.com/winstonajr/mestrion/releases) for prebuilt binaries. To build from source:

```bash
git clone https://github.com/winstonajr/mestrion.git
cd mestrion
make build
make install
```

Install with Go (Go 1.27+ required; `mestrion` is placed in `GOBIN` or `$(go env GOPATH)/bin`):

```bash
go install github.com/winstonajr/mestrion/cmd/mestrion@latest
```

Shell completion is generated locally:

```bash
eval "$(mestrion completion bash)" # add to ~/.bashrc
eval "$(mestrion completion zsh)"  # add to ~/.zshrc
mestrion completion fish           # save as ~/.config/fish/completions/mestrion.fish
mestrion completion powershell | Out-String | Invoke-Expression
```

The completion scripts cover both `mestrion` and `msn`. Agent selection precedence is `--agent`/`-a`, `MESTRION_AGENT`, the last successfully used agent in `~/.config/mestrion/config.json`, then the first installed agent in preference order. See [completion setup](docs/keybindings.md#shell-completion).

`mestrion doctor` reports installed agents, local readiness details, and MCP configuration issues (invalid files, missing commands, duplicate server names, and unset environment references) without printing secrets. ACP initialization checks are opt-in: run `mestrion doctor --acp` (or `--acp --json`) to verify each installed agent's ACP handshake. The check uses a five-second timeout by default, configurable up to 30 seconds with `--acp-timeout`; it does not create an agent session. See [troubleshooting](docs/troubleshooting.md).

The TUI checks GitHub in the background at startup and automatically downloads and installs newer releases after verifying their SHA-256 checksums. The current session continues running; the updated binary is used the next time Mestrion starts. After replacement, Mestrion runs `--version` as a smoke check and automatically restores the previous binary if it fails. Package-manager, source, and `go install` installations are detected and skipped in favor of updating through their installer. Run `mestrion update` to install immediately, `mestrion update --check` to report whether an update is available without installing, or `mestrion update --channel beta` (or `MESTRION_UPDATE_CHANNEL=beta`) to include prereleases. Set `MESTRION_NO_UPDATE=1` to disable automatic updates.

## Backup details and safety

See [backup and restore](docs/backup.md), [sessions](docs/sessions.md), [skills](docs/skills.md), [keybindings and completion](docs/keybindings.md), [troubleshooting](docs/troubleshooting.md), and [security and privacy](docs/security.md).

**Security summary:** Mestrion writes archives locally with mode `0600`; authentication files are omitted unless `--include-auth` is requested. Mestrion does not upload archives or contact agent providers for backup/restore unless you explicitly run `mestrion migrate`, which transfers a staging archive over SSH to the host you name. Restore validates archive paths and symlink targets before writing and rolls back partial extraction failures. If you opt into context transfer during an agent switch, the exact previewed summary is sent to the newly selected agent provider and may contain sensitive details.

## Community and support

Use [GitHub Discussions](https://github.com/winstonajr/mestrion/discussions) for setup questions, usage help, and ideas, and open [issues](https://github.com/winstonajr/mestrion/issues/new/choose) for reproducible bugs and feature requests. See [SUPPORT.md](SUPPORT.md) for all support paths, [GOVERNANCE.md](GOVERNANCE.md) for project roles and decisions, and [SECURITY.md](SECURITY.md) to report a vulnerability privately. Start contributing with a [`good first issue`](https://github.com/winstonajr/mestrion/labels/good%20first%20issue).

## Development

```bash
make check
```

Contributions follow GitFlow and Conventional Commits; see [CONTRIBUTING.md](CONTRIBUTING.md). See the [architecture overview](docs/architecture.md) and [architecture decision records](docs/adr/README.md) for package boundaries, data flows, and design rationale. The project is MIT licensed; see [LICENSE](LICENSE).
