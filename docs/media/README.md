# Regenerating demos

The tapes in `docs/media/tapes/` use the repository's fake ACP agent and the
sanitized fixture in `testdata/demo-home/`. No provider accounts or credentials
are required.

Install [VHS](https://github.com/charmbracelet/vhs), then run:

```sh
make demos
```

The target builds the CLI and fake agent, creates temporary command aliases for
the five supported profiles, copies the fixture to a temporary home, and asks
VHS to regenerate `demo-backup.gif` and `demo-tui.gif`. The temporary files are
removed when the command exits. VHS is intentionally not added as a Go
dependency.

The backup tape demonstrates `msn bk` and a `msn rs --dry-run`; the TUI tape
uses `Ctrl+G` to switch from Claude Code to Codex, then opens the model and
skills pickers and cycles the mode. GIFs are generated artifacts and should be
reviewed before publishing.
