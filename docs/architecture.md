# Architecture

Mestrion is a single Go binary that moves supported AI coding agent state between machines, drives those agents over the Agent Client Protocol (ACP), and updates standalone release binaries safely. It is intentionally local-first: backup and restore read and write local files, and network access is limited to agent processes chosen by the user plus release checks in the updater.

This document describes the package boundaries, the main data flows, and the extension points. Architectural decisions are recorded in [`docs/adr/`](adr/README.md).

## Package map

| Package | Responsibility |
|---|---|
| `cmd/mestrion` | Process entry point. Calls `cli.Run` with `os.Args[1:]` and exits non-zero on error. |
| `cmd/fakeagent`, `internal/testing/fakeagent` | Small ACP test double used by unit and integration tests. |
| `internal/cli` | Command parsing and adapters for `backup`, `restore`, `doctor`, `setup`, `update`, `completion`, agent shortcuts, and language selection. |
| `internal/app` | Composition root. Discovers skills, loads presets, starts the ACP agent process, injects persistence callbacks, and launches the TUI. |
| `internal/agent` | Built-in agent profiles (launch command, arguments, install hints, skill roots, backup entries, auth paths) plus normalization of agent-specific model, mode, and config-option shapes. Also persists `last_agent` and `theme`. |
| `internal/acp` | Minimal ACP client over stdio JSON-RPC. Owns the agent subprocess lifecycle, request/response correlation, session methods, permission responses, and translated events. |
| `internal/tui` | Bubble Tea terminal interface: transcript, prompt composer, model/mode pickers, skills and presets, session resume, permission prompts, agent picker, themes, and update notifications. |
| `internal/backup` | Creates and restores versioned `tar.gz` archives, computes backups plans, snapshots SQLite databases, handles exclusions and auth scrubbing, supports optional age encryption, and validates restore paths/symlinks. |
| `internal/skills` | Discovers `SKILL.md` files across workspace/global roots, renders skill blocks into the prompt, and persists named skill presets. |
| `internal/i18n` | Detects or selects the interface language and resolves inline English/Portuguese message pairs plus the Spanish catalog keyed by English literals, with English as the fallback. |
| `internal/updater` | Fetches GitHub release metadata, selects stable or beta releases, verifies and extracts release assets, detects install sources, replaces the executable, and rolls back failed replacements. |
| `internal/version` | Build-time version, commit, date, and install-source metadata injected with linker flags. |

The dependency direction is `cmd` → `cli` → `app` → domain packages (`acp`, `agent`, `skills`, `tui`) with `backup`, `updater`, `i18n`, and `version` used by the CLI commands. Domain packages do not import the CLI.

## Runtime overview

```mermaid
flowchart LR
  User[User terminal] --> CLI[internal/cli]
  CLI --> App[internal/app]
  CLI --> Backup[internal/backup]
  CLI --> Updater[internal/updater]
  CLI --> Doctor[doctor / setup]
  App --> Skills[internal/skills]
  App --> Profile[internal/agent]
  App --> ACP[internal/acp]
  App --> TUI[internal/tui]
  TUI --> ACP
  TUI --> Profile
  TUI --> Skills
  ACP <-->|stdio JSON-RPC| Agent[Agent adapter process]
  Agent <-->|provider protocol| Provider[Model provider]
  Backend[(Local agent state)] --> Backup
  Backup --> Archive[(tar.gz or age file)]
  Archive --> Restore[restore via internal/backup]
  Updater <-->|HTTPS release metadata and assets| GitHub[GitHub Releases]
```

## Main flows

### CLI startup, ACP session, and TUI

1. `cli.Run` extracts `--lang` first, configures `i18n`, expands shortcuts (`cc`, `cx`, `gm`, `oc`, `cp`, `bk`, `rs`), and dispatches a subcommand or starts the interactive TUI.
2. For the TUI, `agent.Resolve` chooses a profile using the precedence documented in [ADR 0005](adr/0005-configuration-and-precedence.md). `app.Run` discovers skills for that profile, loads presets, starts the agent binary through `acp.Start`, and performs the ACP `initialize` handshake with a 30-second timeout.
3. `tui.Model` creates or loads a session, presents permission requests as they arrive, and translates prompts, available commands, config options, model/mode lists, usage updates, and tool calls into the shared terminal UI. Agent-specific differences are confined to `agent.Profile` and its normalization methods ([ADR 0003](adr/0003-acp-agent-abstraction.md)).
4. Switching agents starts a new ACP process for the selected profile and saves the choice with `agent.SaveLastUsed`. Context transfer is off by default and requires an explicit preview and confirmation before the summary is sent to the new agent.

### Backup

```mermaid
flowchart TD
  Start[backup.Create] --> Plan[buildPlan from profiles and shared entries]
  Plan --> Filter[Apply exclusions, skip transient files, and filter auth paths]
  Filter --> Snapshot[Online SQLite snapshots and OpenCode credential scrubbing]
  Snapshot --> Archive[Write manifest and files/ entries to tar.gz]
  Archive --> Encrypt{Recipients configured?}
  Encrypt -- yes --> Age[Wrap stream with age encryption]
  Encrypt -- no --> Finish[Finalize 0600 archive and remove incomplete output on error]
  Age --> Finish
```

The archive starts with `mestrion-backup.json` (`format: mestrion-backup/v1`) followed by payload entries under `files/`. Each profile contributes `BackupEntries`; `SharedBackupEntries` covers shared `~/.agents/skills`. `AuthPaths` are omitted unless `--include-auth` is set ([ADR 0002](adr/0002-credential-exclusion-by-default.md)). Output is written with mode `0600`; on failure, the incomplete file is removed.

### Inspect and restore

```mermaid
flowchart TD
  Input[restore or backup --list] --> Scan[scanArchive]
  Scan --> Decrypt[Detect and decrypt age layer if present]
  Decrypt --> Tar[Validate manifest format, unique entries, and safe archive paths]
  Tar --> Root[Open destination home with os.Root]
  Root --> Parents[validateRestoreParents]
  Parents --> Conflicts{Existing path conflicts?}
  Conflicts -- yes, no --force --> Abort[Return conflicts without writing]
  Conflicts -- no or --force --> DryRun{Dry run?}
  DryRun -- yes --> Report[Report counts, conflicts, and manifest]
  DryRun -- no --> Write[Extract dirs, files, and symlinks via os.Root]
  Write --> Verify[Re-validate symlink targets after extraction]
  Verify --> Done[Return restored counts]
```

Scanning rejects unsupported formats, duplicate file entries, unsupported tar entry types, absolute or traversal paths, Windows drive prefixes, NUL bytes, and symlink targets that escape the home directory. Existing destinations are detected before writing and refuse overwrite unless `--force` is supplied. If a write fails after symlinks were created, those symlinks are removed. See [backup.md](backup.md) and [security.md](security.md).

### Doctor and setup

`doctor` is read-only by default: it checks agent binaries, credentials presence, MCP configuration (without printing secrets), estimated backup size, and SQLite availability, and emits text or `--json`. `setup` and `doctor --fix` reuse the same report; after explicit confirmation they run the missing profiles' documented install commands via the shell and print login guidance. Default doctor never installs or modifies anything.

### Update and rollback

`update` and the startup background check use the same updater pipeline:

1. Resolve the release channel (`stable` or `beta`). Stable uses the latest published release; beta also considers prereleases.
2. Validate the tag and compare it with the current version. Prerelease or development builds do not self-update.
3. Detect managed installation sources (Homebrew, Scoop, winget, system/AUR paths, `go install`, and source builds). Managed installs are not overwritten; the error includes the appropriate update command.
4. Download the checksums and platform archive only from approved GitHub HTTPS hosts, verify the archive SHA-256, and extract only the expected executable path.
5. Write a temporary executable beside the current binary, preserve its mode, sync it, move the previous binary aside, install the new one, and run `--version`. If that check fails, the previous binary is restored. See [ADR 0004](adr/0004-updater-trust-model.md).

## Extension points

- **New agent profile:** implement a profile constructor in `internal/agent` with binary/arguments, install command and docs URL, skill roots, backup entries, auth paths, and normalization behavior; add it to `agent.All` and `Lookup`; cover aliases, launch arguments, normalization, and backup inclusion/exclusion in tests; update both READMEs, agent guides, and `docs/backup.md`.
- **New backup entry or exclusion:** update the relevant profile's `BackupEntries`/`Skip`/`AuthPaths`, or `SharedBackupEntries` for state shared by multiple agents. Keep default credential exclusion intact.
- **New localized string:** use the existing `i18n.T`/`F`/`N` helpers or TUI `tr`/`trf` wrappers with English and Portuguese literals, and add the English key to the Spanish catalog in `internal/i18n/es.go`. `internal/i18n/i18n_test.go` scans call sites and requires a Spanish entry (and matching locale pairs) for every key. See [CONTRIBUTING.md](../CONTRIBUTING.md#adding-a-language).
- **New release asset or updater rule:** keep host, path, size, and checksum validation explicit; add tests for accepted and rejected inputs; update `docs/security.md` and `docs/distribution.md`.
- **New archive format:** introduce a new format identifier and explicit compatibility path rather than silently changing the meaning of `mestrion-backup/v1` ([ADR 0001](adr/0001-versioned-backup-archive.md)).

## Non-goals and boundaries

- Mestrion does not proxy model API traffic or call provider APIs directly; the ACP adapter process owns provider communication.
- Backup and restore do not upload archives or require a server. Encryption is opt-in; the `0600` file mode is not a substitute for encryption at rest.
- Self-update only replaces standalone release binaries; it does not attempt to take ownership of package-manager or source-built installations.
- The interface currently supports English (`en`), Brazilian Portuguese (`pt-BR`), and Spanish (`es`); other system locales fall back to English.
