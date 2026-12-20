# Custom ACP agents

Mestrion can launch additional ACP-compatible agents from profiles in `~/.config/mestrion/agents.yaml`. Custom profiles are optional and do not change the built-in agent preference order.

```yaml
version: 1
agents:
  - id: local-agent
    name: Local Agent
    command: local-agent-acp
    args: ["--stdio"]
    workspace_skill_dirs: [".local-agent"]
    global_skill_dirs: [".config/local-agent/skills"]
    backup_paths: [".local-agent/config.json"]
    auth_paths: [".local-agent/token.json"]
```

Select a profile with `mestrion --agent local-agent`, switch to it with `/agent local-agent` or `Ctrl+G`, and include its declared state in backups with `mestrion backup --agents local-agent`. `--agents all` also includes custom profiles that declare at least one backup or authentication path. Profiles without declared paths are never included in backups.

All paths are relative to the user's home directory, normalized, and cannot contain globs. `backup_paths` are archived by default; `auth_paths` are included only when `--include-auth` is set. Custom profiles do not inherit any built-in backup or authentication paths. Add only files you intend to move, and use `--include-auth` with care.

Mestrion starts `command` directly without a shell and passes each `args` item as one argument. The command must be installed and available on `PATH` (or be an executable path). Arguments may be visible to other local users in process listings. The `doctor` command can detect a custom profile's binary but does not install custom agents.
