# Sessions

Mestrion can list, search, and export local agent session transcripts without modifying them or uploading anything. Commands read JSONL transcript files directly from agent data directories, or from a Mestrion backup archive with `--archive`.

```bash
mestrion sessions list
mestrion sessions list --agent claude
mestrion sessions list --json
mestrion sessions search deploy --agent codex
mestrion sessions search "release notes" --json
mestrion sessions export <id>
mestrion sessions export <id> --format md
mestrion sessions export <id> --format json
mestrion sessions export <id> --archive old-machine.tar.gz
mestrion sessions list --archive old-machine.tar.gz.age --identity key.txt
```

## Commands

- `sessions list` prints `AGENT`, `UPDATED`, `SIZE`, `ID`, `TITLE`, and `PATH`. `UPDATED` uses the newest transcript timestamp, falling back to file modification time; `SIZE` is the transcript file size.
- `sessions search <query>` matches case-insensitively. Every whitespace-separated term must appear in the title, directory, or visible message text. Human output includes a short snippet; `--json` includes `matches` and `snippet`.
- `sessions export <id>` writes the transcript to stdout as Markdown by default, or as JSON with `--format json` (also `--json`). Export never writes files or modifies sessions.

Common options:

- `--agent <name>` selects `claude`, `codex`, `all` (default), agent aliases such as `cc` and `cx`, or a comma-separated list. Gemini/Antigravity, OpenCode, and GitHub Copilot transcript parsing is not supported; explicitly selecting them prints a warning and skips them.
- `--archive <file>` reads sessions from a Mestrion backup archive instead of the local home directory. The archive manifest and entry paths are validated, and entries are streamed in memory without extracting files to disk.
- `--identity <file>` supplies an age identity for an encrypted archive; without it, Mestrion prompts for the passphrase on a terminal.
- `--json` emits machine-readable JSON. Flags may appear before or after positional arguments.

## Privacy and read-only behavior

Reading is local-only: no session content is uploaded, sent to an agent provider, or written back. Session files are opened read-only, and exports go only to stdout. `--archive` does not extract archive entries to disk.

Transcripts may contain sensitive prompts, paths, and tool output. Protect exported files and `--json` output accordingly.

## Per-agent support and limitations

| Agent | Locations read | Extracted content | Limitations |
|---|---|---|---|
| Claude Code (`claude`) | `~/.claude/projects/**/*.jsonl` | `summary` entries for the title; text blocks from `user` and `assistant` messages; `cwd` and timestamps | Thinking blocks, tool calls (`tool_use`), tool results (`tool_result`), meta entries (`isMeta`), and non-message event types are omitted. Each `.jsonl` file is listed separately, including subagent transcripts. Without a summary, the title comes from the first user message. |
| Codex (`codex`) | `~/.codex/sessions/**/*.jsonl` and `~/.codex/archived_sessions/**/*.jsonl` | `session_meta` ID and cwd; message text from `response_item` message entries and `event_msg` user/agent messages; `turn_context` cwd; timestamps | Function calls, reasoning, tool output, and event types other than user/agent messages are omitted. Duplicate adjacent `event_msg` and `response_item` messages are collapsed. Sessions without `session_meta` use a UUID from the rollout filename as the ID. |
| Gemini/Antigravity, OpenCode, GitHub Copilot | Not parsed | — | Selecting them explicitly emits a warning and returns no sessions; files under their directories are ignored. |

Malformed JSONL lines, unknown event types, and unknown content blocks are skipped, so partially valid or newer transcripts still list and export best-effort. Skipped malformed lines are counted and reported as a warning naming the session and affected line numbers (on stderr in human output, in a `warnings` field in JSON); the malformed payload is never echoed. Empty or completely unrecognized files may still appear with a filename-derived ID and no messages.

## Backup archives

`--archive` reads transcript entries from `mestrion-backup/v2` and `mestrion-backup/v1` archives, including encrypted archives, without restoring them. In JSON output, `archive` is the archive path and `path` is the home-relative entry inside the archive (for example `.claude/projects/-repo/session.jsonl`). Local sessions use an absolute `path` and omit `archive`.

See [backup and restore](backup.md) for archive creation, verification, and encryption.
