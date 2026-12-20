# Backup and restore

Mestrion archives state for Claude Code, Codex, Gemini/Antigravity, OpenCode, and GitHub Copilot. Archives are gzip-compressed tar files with a `mestrion-backup/v1` manifest.

```bash
msn bk
mestrion backup -o old-machine.tar.gz
mestrion backup -agents claude,codex
mestrion backup --include-auth
mestrion backup --encrypt
mestrion backup --recipient age1...
msn rs old-machine.tar.gz
mestrion restore old-machine.tar.gz.age
mestrion restore --identity key.txt old-machine.tar.gz.age
mestrion restore --dest /mnt/new-home --dry-run old-machine.tar.gz
mestrion restore --dest /mnt/new-home --force old-machine.tar.gz
mestrion backup --list old-machine.tar.gz
```

`bk` and `rs` are aliases for `backup` and `restore`.

Backup options: `-o <file>` chooses the archive, `-agents <list>` selects comma-separated agents (default `all`), `--include-auth` includes supported authentication files, and `--force` replaces an existing output archive. Custom ACP profiles can declare additional backup and authentication paths; see [custom agents](custom-agents.md).

`--encrypt` uses an age passphrase prompted twice without echo; `--recipient` encrypts to an age public recipient and implies encryption. Restore detects age archives and prompts for the passphrase, or accepts an age identity file with `--identity`. Protect the passphrase or identity separately from the archive. `--include-auth` emits a warning; encryption is strongly recommended when authentication data is included.

Restore options: `--dest <dir>` selects the destination home, `--identity <file>` supplies an age identity, `--force` permits replacing existing paths, and `--dry-run` reports what would be restored without writing. `backup --list <file>` inspects the manifest and entries without extracting.

Interactive terminals show a live progress bar. Final output reports file counts and byte totals by agent, plus warnings or restore conflicts.

## Archived state

Paths below are relative to the user's home directory.

| Agent | Included | Excluded or conditional |
|---|---|---|
| [Claude Code](agents/claude.md) | `~/.claude` settings, skills, agents/commands, plugins, projects, transcripts and history; `~/.claude.json` global config, MCP servers and project state | Debug logs, caches, downloads, backups, shell snapshots and session environment; `.credentials.json` only with `--include-auth`; macOS Keychain credentials are not archived |
| [Codex](agents/codex.md) | `~/.codex` config, skills, sessions/index, memories, rules, SQLite state/history and plugins | Cache, logs, temporary files, locks/sockets and `vendor_imports`; `auth.json` only with `--include-auth` |
| [Gemini](agents/gemini.md) | `~/.gemini/config`, `antigravity-cli` (except `bin`, `log`, `cache`), `antigravity-acp`, settings, project list and history | `oauth_creds.json`, `google_accounts.json` and `acp_token.json` only with `--include-auth` |
| [OpenCode](agents/opencode.md) | `~/.config/opencode` and `~/.local/share/opencode`, including `opencode.db` and tool output | Logs, shell, snapshots and repos; `auth.json` only with `--include-auth` |
| [Copilot](agents/copilot.md) | `~/.copilot` configuration, MCP settings, session histories and skills | Logs and lock files |
| Shared | `~/.agents/skills` and relative symlinks inside archived trees | Symlinks pointing outside the home directory are skipped with a warning |

For setup commands and failure recovery, see [per-agent setup](agents/) and [troubleshooting](troubleshooting.md).

## SQLite, credentials, and permissions

When `sqlite3` is installed, OpenCode and Codex databases are copied with SQLite's online `.backup`. For OpenCode backups without authentication, the `credential`, `account`, and `env_secret` tables are cleared and the snapshot is vacuumed. If `sqlite3` is unavailable or snapshotting fails, Mestrion copies the raw database and reports a warning.

Authentication files are excluded unless `--include-auth` is set. Archives are created with mode `0600`. If auth is included, use encrypted storage or a trusted transfer channel and remove the archive when migration is complete.

## Restore safety

Restore rejects unexpected archive paths, path traversal, duplicate file entries, unsupported entry types, and symlinks resolving outside the destination home. Existing destinations are reported as conflicts unless `--force` is provided. `--dry-run` scans and validates the archive without writing.

Restore into the target home before starting the agents. Large histories and databases can make archives sizable.
