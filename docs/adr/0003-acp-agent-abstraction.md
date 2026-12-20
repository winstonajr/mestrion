# ADR 0003: ACP agent abstraction and profiles

- Status: Accepted
- Date: 2026-12-19

## Context

Mestrion supports multiple coding agents whose CLI tools, skill locations, authentication files, session state, and model/mode reporting differ. Duplicating the terminal interface or provider integrations for each agent would multiply maintenance and leak agent-specific quirks into the UI. The project needs one protocol boundary and a small profile abstraction for differences that remain.

## Decision

Communicate with each agent through the Agent Client Protocol (ACP) using a single stdio JSON-RPC client in `internal/acp`. The client starts the adapter process, performs `initialize` with protocol version 1, sends session and prompt requests, answers permission requests, and emits typed updates (`session/update`, permission, exit) to the TUI. Unknown agent-to-client requests receive a JSON-RPC method-not-found error rather than being silently accepted.

Per-agent differences live in `agent.Profile` records constructed in `internal/agent`:

- binary name, launch arguments, install command, docs URL, and login hint
- workspace and global skill roots
- backup entries, skipped prefixes, auth paths, and SQLite snapshot flags
- skip-permission arguments/config options
- whether model/mode selection uses config options or dedicated session methods
- normalization of model/mode catalogs and config updates into one UI state

`internal/app` is the composition root. It starts the active profile, passes it to the TUI, and supplies callbacks for discovery, agent switching, and persistence. Switching agents starts a new ACP process for the selected profile; context transfer is opt-in, previewed, and sent as a normal first prompt to the new agent. Built-in profiles and the accepted language pairs are covered by tests, including profile-specific normalization and backup inclusion/exclusion.

## Consequences

- The TUI and CLI work with any adapter that follows the supported ACP subset; adding a profile does not require a new UI.
- Users must install the external agent adapter binaries and authenticate them; Mestrion does not bundle adapters or provider SDKs.
- The ACP client intentionally implements only the methods Mestrion uses. Unsupported protocol features must be added deliberately with tests.
- Agent-specific behavior is still unavoidable in normalization and backup metadata, so profiles need focused tests and documentation in both READMEs, `docs/agents/`, and `docs/backup.md`.
- Provider network traffic and authentication are owned by the adapter/agent process, not by Mestrion.

## Alternatives considered

- **Direct provider SDKs/APIs per agent:** tight coupling, many dependencies, and duplicated auth/model handling.
- **Embedding each agent's own TUI or shell history:** no common session model, permissions, or model/mode normalization.
- **A generic command runner with per-agent branching in the TUI:** quick for a prototype, but spreads quirks across the UI and makes testing harder.

## References

- `internal/acp/client.go`
- `internal/acp/methods.go`
- `internal/agent/agent.go`
- `internal/app/app.go`
- `internal/tui/model.go`
