# Codex

Mestrion launches Codex through the ACP adapter `codex-acp`.

## Install and authenticate

```bash
npm install -g @agentclientprotocol/codex-acp
codex login
```

Requires Node.js, npm, and the Codex CLI. Check that `codex-acp` is on `PATH` with `mestrion doctor`, then launch with `mestrion --agent codex` or `msn cx`.

- Adapter: [`@agentclientprotocol/codex-acp`](https://github.com/agentclientprotocol/codex-acp)
- Override the binary with `--bin /path/to/codex-acp` when it is not on `PATH`.

## Skills

Workspace roots: `.agents/skills`. Global roots: `~/.agents/skills` and `~/.codex/skills`.

## Archived state

Backup includes `~/.codex` (configuration, skills, sessions/index, memories, rules, SQLite state/history, and plugins).

Excluded: `.tmp`, `cache`, `ipc`, `log`, `logs`, `logs_2.sqlite*`, `models_cache.json`, `shell_snapshots`, `thread-writer-locks`, `tmp`, and `vendor_imports`.

Authentication file: `~/.codex/auth.json` is excluded unless `--include-auth` is passed.

## Session inspection

`mestrion sessions list`, `search`, and `export` read `~/.codex/sessions/**/*.jsonl` and `~/.codex/archived_sessions/**/*.jsonl` (or the same entries inside a backup archive) without modifying them. Tool calls, reasoning, and non-message events are omitted; see [sessions](../sessions.md#per-agent-support-and-limitations).

## Known limitations

- SQLite databases are copied through `sqlite3` online backup when `sqlite3` is installed. Without it, Mestrion copies the raw database and reports a warning; a running Codex session may produce an inconsistent copy.
- Model variants are mapped through ACP config options, including reasoning-effort suffixes.
- `--include-auth` archives can contain login credentials; encrypt them and delete them after migration.
