# Cursor

Mestrion launches the official Cursor Agent CLI as an ACP server with `agent acp`.

## Install and authenticate

```bash
curl https://cursor.com/install -fsS | bash
agent login
```

Check that `agent` is on `PATH` with `mestrion doctor`, then launch with `mestrion --agent cursor`. See the [Cursor CLI guide](https://cursor.com/docs/cli/using) for platform-specific installation and usage.

## Skills

Workspace roots: `.cursor/skills` and `.agents/skills`. Global root: `~/.cursor/skills`.

## Archived state

Backup includes `~/.cursor` CLI configuration, rules, skills, and Agent CLI chats. Cursor editor state stored outside this directory is not included.

Authentication file: `~/.cursor/auth.json` is excluded unless `--include-auth` is passed. Credentials held by the operating system keychain are not archived.

## Known limitations

- Mestrion backs up the default `~/.cursor` directory; custom `CURSOR_CONFIG_DIR` and XDG paths are not included.
- Cursor model and mode availability depends on what the ACP server reports.
