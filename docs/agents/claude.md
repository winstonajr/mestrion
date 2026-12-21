# Claude Code

Mestrion launches Claude Code through the ACP adapter `claude-agent-acp`.

## Install and authenticate

```bash
npm install -g @agentclientprotocol/claude-agent-acp
claude-agent-acp --cli auth login
```

Requires Node.js and npm. Check that `claude-agent-acp` is on `PATH` with `mestrion doctor`, then launch with `mestrion --agent claude` or `msn cc`.

- Adapter: [`@agentclientprotocol/claude-agent-acp`](https://github.com/agentclientprotocol/claude-agent-acp)
- Override the binary with `--bin /path/to/claude-agent-acp` when it is not on `PATH`.

## Skills

Workspace roots: `.claude/skills`. Global roots: `~/.claude/skills`.

## Archived state

Backup includes `~/.claude` and `~/.claude.json` (settings, skills, agents, commands, plugins, projects, transcripts, history, and MCP configuration).

Excluded from `~/.claude`: `backups`, `debug`, `downloads`, `ide`, `session-env`, `shell-snapshots`, `statsig`, and `telemetry`.

Authentication file: `~/.claude/.credentials.json` is excluded unless `--include-auth` is passed. macOS Keychain credentials are not archived.

## Session inspection

`mestrion sessions list`, `search`, and `export` read `~/.claude/projects/**/*.jsonl` (or the same entries inside a backup archive) without modifying them. Thinking blocks, tool calls/results, and meta entries are omitted; see [sessions](../sessions.md#per-agent-support-and-limitations).

## Known limitations

- Authentication is not verified by `doctor`; only credential files and the adapter binary are checked.
- `--include-auth` archives can contain login credentials; encrypt them and delete them after migration.
- Claude models and modes are selected through ACP config options, which Mestrion translates into its model and mode pickers.
