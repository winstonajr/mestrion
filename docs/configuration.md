# User Configuration

Mestrion stores user preferences in `~/.config/mestrion/config.json`. The file is optional; missing files fall back to built-in defaults.

## Schema and Example

```json
{
  "default_agent": "claude",
  "last_agent": "claude",
  "language": "en",
  "theme": "default",
  "update_channel": "stable",
  "update_check": true,
  "backup_excludes": [
    "*.log",
    "cache/**"
  ],
  "restore_behavior": "merge",
  "keybindings": {
    "help": "ctrl+?"
  }
}
```

## Fields

| Field | Type | Allowed values | Notes |
| --- | --- | --- | --- |
| `default_agent` | string | Built-in or custom agent ID | Preferred over `last_agent` when `--agent` and `MESTRION_AGENT` are unset. |
| `last_agent` | string | Built-in or custom agent ID | Backward-compatible key updated after interactive sessions. |
| `language` | string | `en`, `pt`, `pt-BR`, `es`, `es-ES` | Used when `--lang` and `MESTRION_LANG` are unset. |
| `theme` | string | Theme ID | Saved TUI theme. |
| `update_channel` | string | `stable`, `beta` | Used when `--channel` and `MESTRION_UPDATE_CHANNEL` are unset. |
| `update_check` | boolean | `true`, `false` | Controls automatic startup update checks unless `MESTRION_NO_UPDATE` is set. |
| `backup_excludes` | string[] | Non-empty glob/path patterns | Default exclusions recorded in user config. |
| `restore_behavior` | string | `merge`, `overwrite`, `backup-existing` | Preferred restore conflict strategy. |
| `keybindings` | object | `{ action: key }` (non-empty strings) | Custom TUI keybinding overrides. |

## Precedence

Settings resolve from highest to lowest priority:

1. Command-line flags (`--agent`, `--lang`, `--channel`)
2. Environment variables (`MESTRION_AGENT`, `MESTRION_LANG`, `MESTRION_UPDATE_CHANNEL`, `MESTRION_NO_UPDATE`)
3. User config (`~/.config/mestrion/config.json`)
4. System locale / built-in defaults

## Inspecting Configuration

```sh
mestrion config
mestrion config --json
mestrion config path
```

`mestrion doctor` and `mestrion doctor --json` also report the active `config_path`.
