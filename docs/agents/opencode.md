# OpenCode

Mestrion launches the OpenCode CLI in ACP mode.

## Install and authenticate

```bash
curl -fsSL https://opencode.ai/v2/install | bash
opencode auth login
```

Check that `opencode` is on `PATH` with `mestrion doctor`, then launch with `mestrion --agent opencode` or `msn oc`. Mestrion passes `acp` to start the ACP server.

- Docs: <https://opencode.ai/docs/cli/>
- Override the binary with `--bin /path/to/opencode` when it is not on `PATH`.

## Skills

Workspace roots: `.opencode/skills`, `.claude/skills`, `.agents/skills`.

Global roots: `~/.config/opencode/skills`, `~/.claude/skills`, `~/.agents/skills`.

## Archived state

Backup includes `~/.config/opencode` and `~/.local/share/opencode`, including `opencode.db` and tool output.

Excluded from `~/.local/share/opencode`: `log`, `shell`, `snapshot`, and `repos`.

Authentication file: `~/.local/share/opencode/auth.json` is excluded unless `--include-auth` is passed.

## Known limitations

- SQLite databases are copied through `sqlite3` online backup when `sqlite3` is installed. Without it, Mestrion copies the raw database and reports a warning; a running OpenCode session may produce an inconsistent copy.
- Without `--include-auth`, OpenCode's `credential`, `account`, and `env_secret` tables are cleared and vacuumed in the database snapshot.
- Models and modes are exposed through ACP config options.
