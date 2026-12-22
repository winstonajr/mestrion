# Backup and restore

Mestrion archives state for Claude Code, Codex, Gemini/Antigravity, OpenCode, GitHub Copilot, Cursor, and Cline. Archives are gzip-compressed tar files with a `mestrion-backup/v2` manifest. The v2 manifest records a SHA-256 hash for every regular file, in addition to file counts and byte totals.

During creation, each regular file is copied into a private staging snapshot and hashed from those same bytes, so every manifest hash always describes the payload stored in the archive even if an agent rewrites a file mid-backup.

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
mestrion restore --agents claude,codex old-machine.tar.gz
mestrion restore --dest /mnt/new-home --dry-run old-machine.tar.gz
mestrion restore --dest /mnt/new-home --force old-machine.tar.gz
mestrion restore --dest /mnt/new-home --merge keep-existing old-machine.tar.gz
mestrion restore --dest /mnt/new-home --merge keep-newer --backup-existing old-machine.tar.gz
mestrion backup --list old-machine.tar.gz
mestrion verify old-machine.tar.gz
mestrion verify --identity key.txt old-machine.tar.gz.age
mestrion backup -o - | mestrion restore -
mestrion backup --recipient age1... -o - | mestrion restore --identity key.txt -
mestrion migrate user@host
mestrion migrate --dry-run user@host
mestrion migrate --agents claude --yes user@host
```

`bk` and `rs` are aliases for `backup` and `restore`.

To inspect sessions without restoring the archive, use `mestrion sessions list --archive <archive>`, `sessions search <query> --archive <archive>`, and `sessions export <id> --archive <archive>`. See [sessions](sessions.md) for supported formats and per-agent limitations.

Backup options: `-o <file>` chooses the archive, `-agents <list>` selects comma-separated agents (default `all`), `--include-auth` includes supported authentication files, `--jobs <n>` sets concurrent file hash workers (default `1`; output is unchanged), and `--force` replaces an existing output archive. Progress output reports throughput and an estimated time remaining. See [performance](performance.md) for benchmarks. Custom ACP profiles can declare additional backup and authentication paths; see [custom agents](custom-agents.md).

`--encrypt` uses an age passphrase prompted twice without echo; `--recipient` encrypts to an age public recipient and implies encryption. Restore detects age archives and prompts for the passphrase, or accepts an age identity file with `--identity`. Protect the passphrase or identity separately from the archive. `--include-auth` emits a warning; encryption is strongly recommended when authentication data is included.

Restore options: `--agents <list>` selects comma-separated agents (default `all`), `--dest <dir>` selects the destination home, `--identity <file>` supplies an age identity, `--force` permits replacing existing paths, and `--dry-run` reports what would be restored without writing. Shared skills are included with a selective restore. Without `--force` or `--merge`, existing paths are conflicts and nothing is written.

`--merge <strategy>` resolves conflicts without discarding data silently: `keep-existing` leaves conflicting destination paths untouched and restores only missing paths, `keep-newer` keeps the destination when it is at least as new as the archived entry and replaces it otherwise, and `prefer-archive` replaces conflicts with the archived entry. `--merge` and `--force` are mutually exclusive. `--backup-existing` moves paths that are replaced into a timestamped directory under `~/.mestrion/restore-backups/` and never deletes the previous content; it applies to overwrites from `--force`, `--merge prefer-archive`, or `--merge keep-newer`. Restore reports the kept, replaced, and backed-up paths, and `--dry-run` predicts those results without writing. The default remains to refuse conflicts. Existing directories are never replaced by archived files or symlinks: `keep-existing` and `keep-newer` keep them, while `--force` and `--merge prefer-archive` fail before writing. `backup --list <file>` inspects the manifest and entries without extracting. `verify <file>` checks archive structure, per-file SHA-256 hashes, and manifest totals without writing; it reports `OK` with file, symlink, directory, and byte totals, or fails with the affected path and a corruption error. Encrypted archives can be verified with `--identity` or the passphrase prompt. Restore also verifies v2 hashes before writing and aborts on a checksum mismatch.
On Windows, restore also runs a destination-aware preflight before writing: it rejects components Windows cannot represent (reserved device names such as `CON` or `NUL`, `<>:"|?*`, trailing dots or spaces) and case-insensitive path collisions, reporting the conflicting archive paths and leaving the destination untouched. POSIX destinations continue to accept POSIX-native names.

## Streaming and remote migration

Use `-o -` to write the archive to stdout and `restore -` to read it from stdin. Human-readable backup summaries and progress go to stderr when streaming, so stdout contains only the archive. Restore spools stdin to a private temporary file (mode `0600`), validates the archive and hashes, and removes the temporary file afterwards. `mestrion backup -o - | mestrion restore -` works on a clean home. For an encrypted stream, create with `--recipient` and restore with `--identity`; the passphrase prompt cannot share stdin with the archive.

`mestrion migrate <user@host>` creates a local staging archive (mode `0600`) and pipes it to `mestrion restore` on the remote host over SSH. It runs the remote `restore --dry-run` first, shows conflicts, asks for confirmation, then transfers the archive again and performs the restore. Options: `--agents` selects the profiles, `--include-auth` opts into sending login credentials with a warning (excluded by default), `--force` permits remote overwrites, `--dest` selects a remote home, `--dry-run` stops after the remote check, `--yes` skips the prompt, and `--remote-bin` selects the remote binary (default `mestrion`). The remote user needs SSH access and `mestrion` available on `PATH`; SSH handles authentication and host keys. The staging archive is deleted locally when the command exits, and the remote restore verifies v2 hashes and rolls back newly created files or overwritten paths if extraction fails. Cancelling at the prompt leaves the remote host unchanged.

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
| [Cursor](agents/cursor.md) | `~/.cursor` CLI configuration, rules, skills and agent chats | Cache and logs; `auth.json` only with `--include-auth`; OS keychain credentials are not archived |
| [Cline](agents/cline.md) | `~/.cline` settings, tasks and session history | Logs; `data/secrets.json` only with `--include-auth` |
| Shared | `~/.agents/skills` and relative symlinks inside archived trees | Symlinks pointing outside the home directory are skipped with a warning |

For setup commands and failure recovery, see [per-agent setup](agents/) and [troubleshooting](troubleshooting.md).

## Backup format compatibility

Mestrion writes `mestrion-backup/v2` archives by default and continues to inspect, verify, and restore archives using the `mestrion-backup/v1` format, including the archive produced by the v0.6.1 release kept in `internal/backup/testdata/` from synthetic Claude settings and skill files. Host-specific metadata was removed from the fixture. The `mestrion_version` manifest field is informational; restore compatibility is determined by the format identifier, not the version of Mestrion that created the archive. Archives with unknown format identifiers are rejected.

The v2 format adds a `hashes` array to the manifest with the home-relative path and hex-encoded SHA-256 digest of each regular file. Symlinks and directories are not hashed. Restore and `mestrion verify` reject v2 archives with missing, malformed, duplicate, or mismatched hashes, and `verify` also checks manifest file, byte, and per-agent totals. The v1 format remains readable without hashes.

Platform CI exercises legacy inspection and restore, conflict handling, path validation, and symlink protection on Linux, macOS, and Windows. The pre-existing-symlink test is skipped when the runner cannot create symlinks. Any future incompatible archive layout must use a new format identifier while retaining v1 and v2 support.

## SQLite, credentials, and permissions

When `sqlite3` is installed, OpenCode and Codex databases are copied with SQLite's online `.backup`. For OpenCode backups without authentication, the `credential`, `account`, and `env_secret` tables are cleared and the snapshot is vacuumed. If `sqlite3` is unavailable or snapshotting fails, Mestrion copies the raw database and reports a warning.

Authentication files are excluded unless `--include-auth` is set. Archives are created with mode `0600`. If auth is included, use encrypted storage or a trusted transfer channel and remove the archive when migration is complete.

## Restore safety

Restore rejects unexpected archive paths, path traversal, duplicate file entries, unsupported entry types, and symlinks resolving outside the destination home. Existing destinations are reported as conflicts unless `--force` or `--merge` is provided. `--dry-run` scans and validates the archive without writing. If extraction fails partway through, restore removes newly created files and directories and restores any overwritten paths from the journal, including files and symlinks moved by `--backup-existing`, leaving no partial restore or backup directory behind. On success, `--backup-existing` keeps the previous files in the timestamped backup directory and removes only internal temporary rollback files.

Restore into the target home before starting the agents. Large histories and databases can make archives sizable.
