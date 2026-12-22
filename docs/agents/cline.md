# Cline

Mestrion launches the Cline CLI in ACP mode with `cline --acp`.

## Install and authenticate

```bash
npm install -g cline
cline auth
```

Credentials are optional until the first session; Cline can prompt you to sign in. Check that `cline` is on `PATH` with `mestrion doctor`, then launch with `mestrion --agent cline`. See the [Cline ACP guide](https://docs.cline.bot/usage/acp) for supported providers and options.

## Skills

Workspace roots: `.cline/skills` and `.agents/skills`. Global root: `~/.cline/skills`.

## Archived state

Backup includes `~/.cline` settings, tasks, and session history. Cline secrets in `~/.cline/data/secrets.json` are excluded unless `--include-auth` is passed.

## Known limitations

- Mestrion backs up the default `~/.cline` directory; custom `CLINE_DIR` and `CLINE_DATA_DIR` paths are not included.
- Model and mode choices depend on what the ACP server reports.
