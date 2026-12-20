# Architecture Decision Records

This directory records short, durable decisions about Mestrion's architecture and trust boundaries. Each record describes the context, the decision, and its consequences so future changes can build on the reasoning rather than reverse-engineering it.

Records are immutable history: to change a decision, add a new record that supersedes the old one instead of rewriting it. Start from the format used below: title, status, context, decision, consequences, and alternatives considered.

| ADR | Status | Decision |
|---|---|---|
| [0001](0001-versioned-backup-archive.md) | Accepted | Use a versioned `mestrion-backup/v1` `tar.gz` archive with a JSON manifest and `files/` payload. |
| [0002](0002-credential-exclusion-by-default.md) | Accepted | Exclude credentials by default and require an explicit opt-in to include supported auth files. |
| [0003](0003-acp-agent-abstraction.md) | Accepted | Drive agents through ACP over stdio and isolate per-agent behavior in profiles. |
| [0004](0004-updater-trust-model.md) | Accepted | Verify GitHub-hosted release checksums, smoke-test the executable, and roll back failed replacements. |
| [0005](0005-configuration-and-precedence.md) | Accepted | Use explicit flags, environment variables, saved config, and defaults in that order. |

For the package map and data flows, see [../architecture.md](../architecture.md).
