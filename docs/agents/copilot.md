# GitHub Copilot

Mestrion launches the GitHub Copilot CLI in ACP mode.

## Install and authenticate

```bash
curl -fsSL https://gh.io/copilot-install | bash
copilot login
```

Check that `copilot` is on `PATH` with `mestrion doctor`, then launch with `mestrion --agent copilot` or `msn cp`. Mestrion passes `--acp` to start the ACP server.

- Docs: <https://docs.github.com/en/copilot/how-tos/set-up/install-copilot-cli>
- Override the binary with `--bin /path/to/copilot` when it is not on `PATH`.

## Skills

Workspace roots: `.github/skills`, `.agents/skills`, `.claude/skills`.

Global roots: `~/.copilot/skills`, `~/.agents/skills`.

## Archived state

Backup includes `~/.copilot` (configuration, MCP settings, session histories, and skills).

Excluded from `~/.copilot`: `logs` and `session-state/.session-operation-locks`.

## Known limitations

- Copilot does not have a dedicated authentication file in the Mestrion profile, so no Copilot credential file is added by `--include-auth`; sign in again on the destination machine with `copilot login`.
- When Mestrion permission skipping is enabled, the `allow_all` session config option is set to `on`.
- Mestrion's shared `~/.agents/skills` directory is archived once as part of the shared backup entries.
