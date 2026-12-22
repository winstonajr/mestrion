# ADR 0005: Configuration and precedence

- Status: Accepted
- Date: 2026-12-19

## Context

Mestrion is used interactively, in scripts, and in CI/containers. It has a small amount of user state to remember (the last successfully used agent and the chosen TUI theme) and several per-invocation choices (agent, language, update channel). Configuration needs predictable precedence, safe writes, and no hidden project-local behavior that could leak across repositories.

## Decision

Use explicit command-line flags first, then environment variables, then saved user configuration, then built-in defaults. Current precedence is:

| Setting | Precedence (highest first) | Notes |
|---|---|---|
| Agent | `--agent`/`-a` → `MESTRION_AGENT` → `last_agent` in config (if installed) → first installed profile → top-ranked profile | Built-in profile order is Claude Code, Codex, Gemini/Antigravity, OpenCode, GitHub Copilot. `--bin` overrides the selected profile binary path. |
| Interface language | `--lang` → `MESTRION_LANG` → `LC_ALL` → `LC_MESSAGES` → `LANG` → English | Explicit values accept `en`, `pt`/`pt-BR`/`pt_BR`, and `es`/`es-ES`/`es_ES`; English, Portuguese, and Spanish locale environment values are detected, and other locales fall back to English. `--lang` accepts values anywhere in the argument list and is applied before command parsing. |
| Update channel | `--channel` → `MESTRION_UPDATE_CHANNEL` → `stable` | Valid values are `stable` and `beta`; invalid explicit values fail. The beta channel includes published prereleases. |
| Automatic update check | disabled when `MESTRION_NO_UPDATE` is `1`, `true`, `yes`, or `on` | Otherwise the TUI may check at startup. `mestrion update` remains available explicitly. |

Saved settings live in `~/.config/mestrion/config.json` relative to the user's home directory. The CLI/TUI reads `last_agent` and `theme` from this file; writes update a single key, preserve unknown keys, create the parent directory with mode `0700`, write a `0600` temporary file, and rename it into place. `last_agent` is saved after a successful interactive run, not for `--list-skills`; `theme` is saved from the TUI.

Skill presets are separate user data stored in `os.UserConfigDir()/mestrion/presets.json` (normally the XDG config directory on Linux). They are selected explicitly with `--preset`/`-p` and do not participate in the agent/language precedence chain.

New settings should follow the same pattern (flag, then environment variable, then optional config key, then default) and must state that precedence in documentation and tests.

## Consequences

- Flags and environment variables make behavior reproducible in scripts without editing user files.
- An explicit unknown agent or language is an error instead of silently falling back; an unsupported system locale falls back to English.
- Saved `last_agent` is only honored if its binary is still installed; otherwise resolution continues to the default order.
- Configuration writes are atomic and preserve unrelated keys, but the file currently stores only a small subset of settings (`last_agent`, `theme`); language and update policy are controlled by flags/environment rather than config keys.
- There is no project-local config file, avoiding accidental state or behavior changes between repositories.

## Alternatives considered

- **One TOML/YAML config file for every setting:** richer, but adds parsing, migration, and precedence surface before there is demonstrated need.
- **Configuration only through flags:** predictable, but awkward for repeated interactive choices such as agent and theme.
- **Project-local `.mestrion` files:** convenient per repository, but can surprise users and complicate trust/approval boundaries.

## References

- `internal/cli/cli.go`
- `internal/cli/update.go`
- `internal/agent/config.go`
- `internal/i18n/i18n.go`
- `internal/skills/presets.go`
- `internal/tui/model.go`
