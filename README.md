# Mestrion

English | [Português](README.pt-BR.md)

[![Go Version](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat-square&logo=go)](https://golang.org)
[![Protocol: ACP](https://img.shields.io/badge/protocol-ACP-blue?style=flat-square)](https://agentclientprotocol.com)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg?style=flat-square)](LICENSE)

Terminal UI to drive the five most popular coding agents over the Agent Client Protocol (ACP) — Claude Code, OpenAI Codex, Gemini (Antigravity CLI), OpenCode, and GitHub Copilot — with one-command backup and restore of every agent's configuration, skills, MCP setup, and full session history for migrating between machines.

## Features

- **One TUI, five native ACP agents**: runs `claude-agent-acp`, `codex-acp`, `agy acp` (Gemini), `opencode acp`, and `copilot --acp` over stdio JSON-RPC, with no PTY scraping or custom adapter layer. Automatically picks the first installed agent in preference order and normalizes models, modes, and reasoning levels across agents.
- **Portable backup & migration**: `mestrion backup` packs all agents' configs, skills, MCP setup, and complete session histories into a single `.tar.gz`; `mestrion restore` brings everything back on another machine. Auth tokens are excluded by default, SQLite databases are snapshotted (with OpenCode credentials scrubbed), and restore validates paths and symlinks.
- **Visible backup progress**: interactive terminals show a live progress bar during backup and restore, followed by per-agent file/size totals and warning or conflict counts.
- **Session continuity**: continue the most recent session of the current directory (`-c`), pick any session interactively (`--resume` or `Ctrl+R`), resume by ID (`-r`), or start a fresh session (`Ctrl+N`); new sessions can also start with a model, mode, and skill preset.
- **Skills & presets**: fuzzy skill selector (`Ctrl+S`) with multi-select, inline `/skill-name` attachment with `Tab` completion, and full `SKILL.md` content injected once per session as a prompt resource block. Save and apply reusable skill presets from the picker.
- **Models, modes & reasoning**: model picker (`Ctrl+L`) that understands Claude's config-option models, Codex's `model[effort]` variants, Gemini's model-family + reasoning-level layout, OpenCode's flat model list, and Copilot's duplicates; cycle modes with `Shift+Tab` or set `--model` / `--mode` at launch.
- **Permission handling**: per-request permission overlay with option keys, allow-once/reject shortcuts, and a queue counter for pending requests; `--dangerously-skip-permissions` auto-approves prompts and applies each agent's native skip mode where available.
- **Terminal workflow**: Bubble Tea UI with Markdown rendering, collapsible thinking and tool-output visibility, mouse/keyboard scrolling, fuzzy command palette (`Ctrl+K`), slash commands, and live usage/status updates.
- **Safe by default**: backup archives use a versioned manifest, reject path traversal and symlinks escaping the home directory, refuse to overwrite on restore without `--force`, and support `--dry-run` previews.

The interface defaults to English and supports Brazilian Portuguese. Select a language with `--lang en` or `--lang pt-BR`; `MESTRION_LANG` and the system locale are also detected.

## Supported Agents

Ordered from most to least used. The default agent is the first one whose binary is found on `PATH` (Claude Code → Codex → Gemini → OpenCode → GitHub Copilot).

| Order | `--agent` | Binary | ACP adapter / notes |
|---|---|---|---|
| 1 | `claude` | `claude-agent-acp` | `@agentclientprotocol/claude-agent-acp`; models and modes exposed as config options; aliases: `claude-code`, `claude-agent-acp` |
| 2 | `codex` | `codex-acp` | `@agentclientprotocol/codex-acp`; uses `modelId[effort]` variants; alias: `codex-acp` |
| 3 | `gemini` | `agy acp` | Antigravity CLI (Gemini); aliases: `agy`, `antigravity` |
| 4 | `opencode` | `opencode acp` | OpenCode CLI; flat model list exposed as config options |
| 5 | `copilot` | `copilot --acp` | GitHub Copilot CLI; alias: `github-copilot` |

Agents not installed are flagged in `--help` and rejected with a clear error. Use `--bin <path>` to point at a different executable.

## Quick Start

### Prerequisites

- Go 1.27+ to build from source, or install the prebuilt binary with the one-line installer below (Windows: `.zip` from [Releases](https://github.com/winstonajr/mestrion/releases))
- At least one supported agent installed and authenticated (official curl installers):
  - **Claude Code**: `curl -fsSL https://claude.ai/install.sh | bash`, then authenticate with `claude` (`/login`)
  - **Codex**: `curl -fsSL https://chatgpt.com/codex/install.sh | sh`, then `codex login`
  - **Gemini (Antigravity CLI)**: `curl -fsSL https://antigravity.google/cli/install.sh | bash`, then `agy login`
  - **OpenCode**: `curl -fsSL https://opencode.ai/v2/install | bash`, then `opencode auth login`
  - **GitHub Copilot**: `curl -fsSL https://gh.io/copilot-install | bash`, then `copilot login`
- Claude Code and Codex run through the ACP adapters `claude-agent-acp` and `codex-acp`; make sure the adapter binaries are on `PATH` (or pass `--bin`)
- Optional: `sqlite3` CLI for consistent online snapshots of OpenCode and Codex databases during backup (without it, databases are copied raw with a warning)

### Install

#### One-line installer (Linux, macOS, and WSL)

```bash
curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh
```

The script detects your OS and architecture, downloads the latest release, verifies its SHA-256 checksum, and installs `mestrion` to `~/.local/bin` (or `/usr/local/bin` when run as root). If `~/.local/bin` is not on your `PATH` yet:

```bash
export PATH="$HOME/.local/bin:$PATH"
```

Pin a specific version or choose another destination with flags or environment variables:

```bash
curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh -s -- --version vX.Y.Z
curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh -s -- --dir "$HOME/bin"
MESTRION_INSTALL_DIR="$HOME/bin" curl -fsSL https://raw.githubusercontent.com/winstonajr/mestrion/main/install.sh | sh
```

`install.sh` and `install.ps1` are attached to every [Release](https://github.com/winstonajr/mestrion/releases). Windows users can run `irm https://raw.githubusercontent.com/winstonajr/mestrion/main/install.ps1 | iex`; see [package manager and installer details](docs/distribution.md).

#### Manual download

Download the archive for your OS/architecture (Linux, macOS, or Windows; `amd64` or `arm64`) from [Releases](https://github.com/winstonajr/mestrion/releases), verify it against the published checksums, and put `mestrion` on your `PATH`.

### Build from Source

```bash
git clone https://github.com/winstonajr/mestrion.git && cd mestrion
make build
make install    # installs to ~/.local/bin/mestrion
```

Or install directly with Go:

```bash
go install github.com/winstonajr/mestrion/cmd/mestrion@latest
```

Run it:

```bash
msn                      # short alias for mestrion
mestrion                 # new session with the first installed agent in preference order
msn cx -c                # continue the latest Codex session in this directory
```

`make install` installs both `mestrion` and `msn`. The installer skips the `msn` symlink if a command with that name already exists on `PATH`. `msn` was chosen over `mst` (used by Mellanox Software Tools) and `mtn` (used by the Monotone SCM).

## Usage

```bash
mestrion                                    # default agent in the current directory
mestrion --agent claude                     # choose the agent
mestrion --agent codex -c                   # continue the latest Codex session in this directory
mestrion --agent gemini --mode plan         # agent-specific mode
mestrion --resume                           # pick a session interactively
mestrion -r <session-id>                    # resume a session by ID
mestrion --agent opencode \
  --model opencode/deepseek-v4.1-flash-free \
  --mode build                              # model and mode are agent-specific
mestrion --preset backend                   # attach a saved skill preset to the first message
mestrion --dangerously-skip-permissions      # auto-approve permission requests
mestrion --list-skills                      # list discovered skills and exit
mestrion doctor --json                      # inspect local agent and backup readiness
mestrion --version
mestrion --lang pt-BR
mestrion cc               # launch Claude Code
mestrion bk               # backup alias
mestrion rs backup.tar.gz # restore alias
mestrion completion bash # generate shell completion
mestrion update # checks latest release and prints checksum-verified installer instructions
```

Agent shortcuts: `cc` (Claude), `cx` (Codex), `gm` (Gemini), `oc` (OpenCode), and `cp` (Copilot). Install generated completion with `eval "$(mestrion completion bash)"` in `~/.bashrc`, `eval "$(mestrion completion zsh)"` in `~/.zshrc`, or save `mestrion completion fish` as `~/.config/fish/completions/mestrion.fish`. PowerShell: `mestrion completion powershell | Out-String | Invoke-Expression`.

`mestrion update` makes a network request to GitHub only when explicitly invoked. It does not install automatically; use the displayed release instructions to update.

### CLI Options

| Option | Description |
|---|---|
| `--agent <id>` | Agent profile: `claude` (`claude-code`, `claude-agent-acp`), `codex` (`codex-acp`), `gemini` (`agy`, `antigravity`), `opencode`, or `copilot` (`github-copilot`). Defaults to the first installed agent in preference order |
| `-a <id>` | Short form of `--agent` |
| `--bin <path>` | Override the agent binary path |
| `-c` | Continue the most recent session for the current directory |
| `--resume` | Choose a session to resume from an interactive picker |
| `-r <id>` | Resume a session by ID |
| `--model <id>` | Model ID for the session (agent-specific) |
| `-m <id>` | Short form of `--model` |
| `--mode <id>` | Mode ID for the session (agent-specific) |
| `--preset <name>` | Attach a saved skill preset to the first message |
| `-p <name>` | Short form of `--preset` |
| `--dangerously-skip-permissions` | Auto-approve permission requests and enable native skip mode where supported |
| `--list-skills` | List discovered skills and exit |
| `--version` | Print the version and exit |
| `--lang <locale>` | Set the interface language: `en` or `pt-BR` |
| `-h`, `--help` | Show usage and available agents |

Agent selection precedence: `--agent` / `-a`, `MESTRION_AGENT`, the last successfully used agent in `~/.config/mestrion/config.json`, then the first installed agent in preference order. The config file is written with mode `0600`.

### Doctor

`mestrion doctor` reports installed agent binaries, their version output, detected credential-file presence (without reading or printing credentials), estimated archive bytes, SQLite availability, and backup warnings. Credential-file presence does not verify that an agent is currently authenticated. Use `mestrion doctor --json` for machine-readable output.

## Backup and Restore

Mestrion's differentiator is moving all of your agents to a new PC without losing any session history:

```bash
mestrion backup                               # all agents -> mestrion-backup-YYYYMMDD-HHMMSS.tar.gz
mestrion backup -o old-pc.tar.gz              # choose the output file
mestrion backup -agents claude,codex          # subset of agents (or "all")
mestrion backup --include-auth                # include login tokens (excluded by default)
mestrion backup --encrypt                     # encrypt with a passphrase (prompted, not echoed)
mestrion backup --recipient age1...            # encrypt for an age public key
mestrion backup --list old-pc.tar.gz          # inspect without extracting
mestrion restore old-pc.tar.gz                # restore into the current home
mestrion restore old-pc.tar.gz.age            # prompt for the age passphrase
mestrion restore --identity key.txt old-pc.tar.gz.age # decrypt with an age identity file
mestrion restore --dest /mnt/pc2 --dry-run backup.tar.gz   # preview without writing
mestrion restore --dest /target --force backup.tar.gz      # overwrite existing files
```

`--encrypt` uses an age scrypt passphrase, prompted twice without echo; `--recipient` encrypts to an age public recipient and implies `--encrypt`. Restore detects encrypted archives automatically and prompts for the passphrase, or accepts an age identity file with `--identity`. Protect passphrases and identity files separately from the archive. Combining `--include-auth` with encryption is recommended; the command warns when authentication data is included.

Backup flags: `-o <file>` (output archive), `-agents <list>` (comma-separated, default all), `--include-auth`, `--encrypt`, `--recipient <age1...>`, `--force` (overwrite existing archive), and `--list <archive>` (inspect without extracting).

Restore flags: `--dest <dir>` (destination, default user home), `--identity <file>` (age identity for recipient-encrypted archives), `--force` (overwrite existing paths), `--dry-run` (report counts and sizes only).

What goes into the archive (paths relative to the home directory):

| Agent | Archived | Excluded / conditional |
|---|---|---|
| **Claude Code** | `~/.claude` (settings, skills, agents/commands, plugins, projects and session transcripts, history) and `~/.claude.json` (global config, MCP servers, project state) | Debug logs, caches, downloads, backups, shell snapshots and session env skipped; `.credentials.json` only with `--include-auth` (macOS Keychain credentials are not archived) |
| **Codex** | `~/.codex` (`config.toml`, skills, sessions, session index, memories, rules, SQLite state/history, plugins) | Cache, logs, tmp directories, locks/sockets and `vendor_imports`; `auth.json` only with `--include-auth` |
| **Gemini** | `~/.gemini/config`, `~/.gemini/antigravity-cli` (except `bin`, `log`, `cache`), `~/.gemini/antigravity-acp`, `~/.gemini/settings.json`, `projects.json`, `history` | `oauth_creds.json`, `google_accounts.json`, `acp_token.json` only with `--include-auth` |
| **OpenCode** | `~/.config/opencode`, `~/.local/share/opencode` (including `opencode.db` and `tool-output`) | Logs, `shell`, `snapshot`, `repos`; `auth.json` only with `--include-auth` |
| **Copilot** | `~/.copilot` (config, MCP config, `session-state` histories, skills) | Logs and lock files |
| **Shared** | `~/.agents/skills` and relative symlinks inside archived trees (for example `~/.copilot/skills/*` → `~/.gemini/config/skills/*`) | Symlinks pointing outside the home directory are skipped with a warning |

Notes:

- Archives are gzip-compressed tar files with a `mestrion-backup/v1` manifest (`mestrion-backup.json`).
- `opencode.db` and Codex `.sqlite` databases are copied with SQLite's online `.backup`; for OpenCode without auth, the `credential`, `account`, and `env_secret` tables are cleared and the database is vacuumed before archiving. If `sqlite3` is missing or fails, the raw file is copied with a warning.
- Without `--include-auth`, no tokens travel in the archive: log in again on the new machine, or use `--include-auth` (the archive is created with mode `0600`).
- Run `mestrion restore` on the destination before opening the agents. Claude and Codex session histories, as well as Gemini's `brain/` artifacts and conversation databases, can make full archives large (hundreds of MB compressed for heavy usage).
- Restore refuses conflicts unless `--force` is given and rejects malicious paths or symlinks that escape the destination home.

## Skills

Mestrion discovers skills from each agent's own locations, with the workspace taking precedence over global roots (the first root defining a name wins). SKILL.md files are read from `<root>/<skill-name>/SKILL.md`; symlinked skill directories are supported.

| Agent | Workspace roots (current directory up to the repo root) | Global roots |
|---|---|---|
| **Claude Code** | `.claude/skills` | `~/.claude/skills` |
| **Codex** | `.agents/skills` | `~/.agents/skills`, `~/.codex/skills` |
| **Gemini** | `.agents/skills`, `.agent/skills`, `_agents/skills`, `_agent/skills` | `~/.gemini/config/skills`, `~/.gemini/antigravity-cli/skills`, `~/.gemini/antigravity-cli/builtin/skills` |
| **OpenCode** | `.opencode/skills`, `.claude/skills`, `.agents/skills` | `~/.config/opencode/skills`, `~/.claude/skills`, `~/.agents/skills` |
| **Copilot** | `.github/skills`, `.agents/skills`, `.claude/skills` | `~/.copilot/skills`, `~/.agents/skills` |

- `Ctrl+S` opens the skill picker: fuzzy search, `Space` toggles items, `Enter` confirms.
- `Ctrl+A` in the picker saves the current selection as a preset; `Tab` switches to the presets tab, where `Enter` applies and `Ctrl+X` deletes a preset.
- Typing `/skill-name` in the message attaches the skill inline; `Tab` completes.
- Each skill is embedded as a resource containing the full `SKILL.md`, once per session.
- Presets are stored in `~/.config/mestrion/presets.json`.

## Keyboard Shortcuts

- `Enter` / `Alt+Enter` : send message / insert newline.
- `Esc` : close an overlay, clear suggestions, or cancel the running turn.
- `Ctrl+R` : open the session picker (`Enter` resumes, arrows navigate).
- `Ctrl+N` : start a new session.
- `Ctrl+K` : open the command palette (local and agent slash commands).
- `Ctrl+L` (or `/modelo`) : open the model picker (`↑`/`↓` selects a model, `←`/`→` adjusts reasoning level when the agent exposes levels, `Enter` applies).
- `Ctrl+S` : open the skill picker (`Space` toggles, `Enter` confirms, `Tab` switches tabs, `Ctrl+A` saves a preset, `Ctrl+X` deletes a preset).
- `Shift+Tab` : cycle through the agent's modes (e.g. Claude `default`, `acceptEdits`, `plan`, `auto`, `bypassPermissions`; Codex `read-only`, `workspace-write`, `agent`, `agent-full-access`; Gemini `default`, `accept-edits`, `auto`, `plan`; Copilot `Agent`, `Plan`, `Autopilot`; OpenCode `build`, `plan`).
- `Ctrl+T` : show or hide thinking blocks.
- `Ctrl+O` : show or hide tool outputs.
- `PgUp` / `PgDn` or mouse wheel : scroll the transcript.
- `Ctrl+C` : clear the input, cancel the turn, or quit on the second press.
- `Ctrl+D` : quit.
- Permission prompt: `Y` or `Enter` allows once, `N` rejects, `1`–`9` picks an option, `Esc` cancels; queued requests show `+N`.

## Development and Testing

```bash
go test -v -race ./...
go vet ./...
```

Makefile targets:

```bash
make build         # compile bin/mestrion with version, commit, and date via ldflags
make install       # install to ~/.local/bin/mestrion
make test          # unit tests
make test-race     # tests with the race detector
make coverage      # coverage report (coverage.out + coverage.html)
make check         # gofmt check + go vet + unit tests
make lint          # check + golangci-lint if available
make fmt / tidy    # formatting and go.mod maintenance
```

### CI and Releases

- **CI** checks formatting, `go vet`, module tidiness, and race tests on pushes to `main`, `develop`, and working branches, and on pull requests.
- **Release** runs on every push to `main` (and can be dispatched manually): it verifies the code, computes the next SemVer tag from Conventional Commits since the latest `vX.Y.Z` tag (`fix`/`perf` → patch, `feat` → minor, `!` or `BREAKING CHANGE:` → major, other types or docs-only changes do not create a tag), builds Linux, macOS, and Windows binaries for `amd64` and `arm64`, and publishes the tag, archives, and `sha256sum` checksums to GitHub Releases.

## Contributing

This project follows **GitFlow** and [Conventional Commits](https://www.conventionalcommits.org/):

- Primary branches: `main` (releases) and `develop` (integration).
- Working branches: `feature/*`, `fix/*`, `docs/*`, `ci/*`, `chore/*`.
- Commit format: `<type>(scope): short imperative description` (e.g., `feat(backup): add gzip archive restore`, `fix(tui): handle flat model lists`). Breaking changes use `!` or a `BREAKING CHANGE:` footer; release tags are derived from these commit types.

## License

Distributed under the **MIT** License. See [LICENSE](LICENSE) for more information.
