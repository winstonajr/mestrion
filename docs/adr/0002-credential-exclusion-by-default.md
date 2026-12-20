# ADR 0002: Credential exclusion by default

- Status: Accepted
- Date: 2026-12-19

## Context

Agent state mixes valuable user configuration and session history with login tokens, API keys, and account databases. Moving state to another machine is a common time to accidentally copy credentials into unencrypted archives, shared storage, or support bundles. Most migrations only need configuration, skills, and history; users can re-authenticate on the destination.

## Decision

Exclude authentication files by default. Each agent profile lists credential-bearing paths in `AuthPaths`; backup planning omits them unless the user passes `--include-auth`. When authentication is excluded, supported OpenCode credential tables are also scrubbed from SQLite snapshots. Shared backup rules skip symlinks that point outside the user's home.

Archives are created with filesystem mode `0600` on a best-effort atomic path: incomplete output is removed on error. `--include-auth` is an explicit opt-in and emits a warning; users are encouraged to combine it with `backup --encrypt` (age passphrase) or `backup --recipient` (age public key). Restore does not upload archives; age-encrypted archives can be decrypted with a prompted passphrase or `--identity`.

`doctor` reports whether credential files are present without reading secret values into output, and backup/restore must not print credential contents.

## Consequences

- Migrated agents usually require a fresh login on the destination. This is expected and documented.
- `0600` protects against other local users on a POSIX system, not against someone who obtains the archive or has access as the same user; encryption is still required for untrusted storage or transfer.
- Agent profiles must keep `AuthPaths` current when upstream agents move or rename login files.
- Scrubbing OpenCode SQLite tables can remove more than credentials from the snapshot; it is limited to the documented credential/account/env-secret tables when auth is excluded.
- Default backups remain usable without passphrase prompts or key management.

## Alternatives considered

- **Include credentials by default:** more convenient for a full clone, but unacceptable risk for routine migration and accidental sharing.
- **Encrypt by default with a mandatory passphrase:** safer at rest, but breaks non-interactive and unattended backups and adds key-loss risk for routine migrations.
- **Exclude all files that might contain secrets by filename heuristics:** misses agent-specific storage and can silently drop useful configuration; explicit per-profile paths are testable.

## References

- `internal/agent/agent.go`
- `internal/backup/backup.go`
- `docs/backup.md`
- `docs/security.md`
