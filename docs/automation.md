# Automation and Non-Interactive Mode

Use `mestrion run` to execute a prompt without launching the TUI.

## Examples

```sh
# Plain text output
mestrion run -p "Summarize the latest changes"

# Prompt via stdin
echo "Review this diff" | mestrion run --json

# Streaming JSON Lines events
mestrion run -p "Check test status" --output-format jsonl

# Machine-readable backup and restore
mestrion backup -o backup.tar.gz --json
mestrion restore --dry-run --json backup.tar.gz
mestrion doctor --json
```

## Output Formats

- `text`: prints the redacted final agent output to stdout.
- `json`: prints a single JSON object containing `agent`, `session_id`, `output`, `stop_reason`, `exit_code`, `events`, and `error` (on failure).
- `jsonl`: emits one JSON event per line (`message`, `tool_call`, `permission`) followed by a final `result` event.

All structured and text outputs redact common credential patterns (API keys, bearer tokens, GitHub tokens, AWS access keys, Slack tokens).

## Exit Codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Invalid flags, missing prompt, or general local error |
| `2` | Agent failure (start, handshake, or protocol error) |
| `3` | Permission denied in non-interactive mode (without `--dangerously-skip-permissions`) |
| `4` | Execution timeout (`--timeout`) |

## Non-TTY and Color

`mestrion run`, `backup --json`, `restore --json`, and `doctor --json` work without a TTY and respect `NO_COLOR`.
