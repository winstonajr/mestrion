# Keybindings and shell completion

## Keyboard shortcuts

| Key | Action |
|---|---|
| `Enter` / `Alt+Enter` | Send message / insert newline |
| `Esc` | Close an overlay, clear suggestions, or cancel the running turn |
| `Ctrl+R` | Open the session picker |
| `Ctrl+N` | Start a new session |
| `Ctrl+K` | Open the command palette |
| `Ctrl+G` or `/agent` (`/agente` in Brazilian Portuguese) | Open the agent picker |
| `Ctrl+L` or `/model` or `/modelo` | Open the model picker |
| `/theme` (`/tema` in Brazilian Portuguese) or `Ctrl+K` → “Change theme” | Choose Ion, Ember, Grove, or Paper |
| `Ctrl+S` | Open the skills picker |
| `Shift+Tab` | Cycle the current agent's modes |
| `Ctrl+T` | Show or hide thinking blocks |
| `Ctrl+O` | Show or hide tool output |
| `PgUp` / `PgDn` or mouse wheel | Scroll the transcript |
| `Ctrl+C` | Clear input, cancel a turn, or quit on the second press |
| `Ctrl+D` | Quit |

Permission prompt: `Y` or `Enter` allows once, `N` rejects, `1`–`9` chooses an option, and `Esc` cancels. Queued requests show `+N`.

The command palette (`Ctrl+K`) includes a **Keyboard shortcuts** reference. Overlay-specific hints take precedence while an overlay is open.

The agent picker marks the active profile and unavailable binaries. Switching starts a new session; if a turn or permission request is pending, Mestrion asks before cancelling it. Optional context transfer is disabled by default and shows the exact summary for review before it is sent to the selected provider.

The theme picker offers Ion, Ember, Grove, and Paper. The selected theme is saved in `~/.config/mestrion/config.json` and adapts its colors to light or dark terminals.

## Shell completion

Generate and load completion for both `mestrion` and `msn`:

```bash
eval "$(mestrion completion bash)" # ~/.bashrc
eval "$(mestrion completion zsh)"  # ~/.zshrc
mestrion completion fish           # save as ~/.config/fish/completions/mestrion.fish
mestrion completion powershell | Out-String | Invoke-Expression
```

The generated scripts complete agent shortcuts, the agent flag, common options, backup/restore aliases, and subcommands. Completion is context-aware for `backup`/`bk`, `restore`/`rs`, and `migrate`: each command offers its own flags (for example `--encrypt`, `--recipient`, and `--list` for backup; `--dest`, `--identity`, and `--dry-run` for restore), archive files are completed for restore positional arguments and `backup --list`, file-valued options such as `-o` and `--identity` complete paths, and `--dest` completes directories. This works for both `mestrion` and `msn` across bash, zsh, fish, and PowerShell.
