# Gemini (Antigravity CLI)

Mestrion launches Gemini models through the Antigravity CLI `agy` in ACP mode.

## Install and authenticate

```bash
curl -fsSL https://antigravity.google/cli/install.sh | bash
agy login
```

Check that `agy` is on `PATH` with `mestrion doctor`, then launch with `mestrion --agent gemini` or `msn gm`. Mestrion passes `acp` to start the ACP server.

- CLI and docs: <https://antigravity.google/docs/cli>
- Override the binary with `--bin /path/to/agy` when it is not on `PATH`.

## Skills

Workspace roots: `.agents/skills`, `.agent/skills`, `_agents/skills`, `_agent/skills`.

Global roots: `~/.gemini/config/skills`, `~/.gemini/antigravity-cli/skills`, and `~/.gemini/antigravity-cli/builtin/skills`.

## Archived state

Backup includes `~/.gemini/config`, `~/.gemini/antigravity-cli`, `~/.gemini/antigravity-acp`, `~/.gemini/settings.json`, `~/.gemini/projects.json`, and `~/.gemini/history`.

Excluded from `~/.gemini/antigravity-cli`: `bin`, `log`, and `cache`.

Authentication files: `~/.gemini/oauth_creds.json`, `~/.gemini/google_accounts.json`, and `~/.gemini/antigravity-acp/acp_token.json` are excluded unless `--include-auth` is passed.

## Known limitations

- `--dangerously-skip-permissions` is passed to `agy` when Mestrion permission skipping is enabled.
- `--include-auth` archives can contain login tokens and account metadata; encrypt them and delete them after migration.
