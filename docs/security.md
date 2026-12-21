# Security and privacy

## What is archived

Backups include the supported agent configuration, MCP setup, skills, and session history described in [backup.md](backup.md). Authentication files and tokens are excluded by default. Some SQLite databases are snapshotted online; OpenCode credential tables are scrubbed when authentication is excluded.

With `--include-auth`, supported login files are added to the archive and a warning is shown. They can grant access to accounts: use this only when necessary, encrypt the archive, protect the passphrase or identity file separately, transfer it through a trusted channel, and delete it securely after migration. Archives are created with filesystem mode `0600`.

Use `backup --encrypt` for an age passphrase or `backup --recipient <age-public-key>` for public-key encryption. Restore detects encrypted archives and prompts for the passphrase; `--identity` selects a recipient identity file.

## Local processing

Backup and restore operate on local files. Mestrion does not upload archives, configuration, or session history automatically; only the explicit `mestrion migrate <user@host>` command transfers a staging archive over SSH to the host you name. The TUI sends user prompts to whichever agent CLI the user selected; that agent may communicate with its provider according to its own behavior and configuration. If the user confirms context transfer while switching agents, the exact previewed summary is sent as the first message to the newly selected agent and may contain sensitive conversation details.

The TUI checks GitHub for a newer release in the background at startup. When one is available, Mestrion downloads the platform archive and its release checksum, verifies SHA-256, then replaces the installed executable. The running process continues unchanged and uses the new binary on the next launch. After replacement, the new binary must answer `--version` or the previous binary is restored automatically. Package-manager, source-build, and `go install` binaries are not overwritten; `mestrion update` explains how to update them. Only release metadata, the archive, and checksum are requested; no backup or conversation data is sent. `mestrion update --check` only queries release metadata and reports whether an update is available; `--channel beta` (or `MESTRION_UPDATE_CHANNEL=beta`) selects published prereleases and defaults to `stable`. Set `MESTRION_NO_UPDATE=1` to disable automatic updates. The explicit `mestrion update` command performs the same verified installation immediately.

## Restore validation

The archive manifest is versioned. Restore rejects unexpected paths, traversal, duplicate file entries, unsupported entry types, and symlinks whose targets escape the destination home. Existing paths are left untouched unless `--force` is explicitly supplied. Review archives from untrusted sources and use `--dry-run` before restoring them.

## Fuzz testing and crash triage

`internal/backup/fuzz_test.go` contains fuzz targets for plain and age-encrypted archive parsing, archive entry path cleaning, restore parent validation, and symlink target resolution. Committed seeds under `internal/backup/testdata/fuzz/` replay on every `go test` run, including `make check`.

Run one target locally:

```bash
go test ./internal/backup -run='^$' -fuzz='^FuzzScanArchive$' -fuzztime=30s
```

Go accepts one `-fuzz` target per invocation. The Fuzz workflow runs a short bounded session for every target on pull requests and pushes to `develop` and `main`, runs longer weekly sessions, and can be dispatched manually with a custom duration.

When a target fails:

1. Keep the failing input written by Go under `internal/backup/testdata/fuzz/<Target>/`, or download the workflow's `fuzz-failure-<Target>` artifact.
2. Reproduce it as a normal test seed with `go test ./internal/backup -run='^Fuzz<Target>$'`.
3. Minimize the input when practical, fix the parser or path validation, and add a focused assertion if the existing checks do not describe the failure clearly.
4. Commit the minimized input as a regression seed and verify `make check` plus a short `-fuzz` pass.
5. Never relax path or symlink validation merely to silence a crash; report security-relevant findings privately as described below.

## Reporting a vulnerability

Please report security issues privately through [GitHub Security Advisories](https://github.com/winstonajr/mestrion/security/advisories/new), rather than opening a public issue. See [SECURITY.md](../SECURITY.md) for reporting details.
