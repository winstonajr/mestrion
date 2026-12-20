# ADR 0001: Versioned backup archive format

- Status: Accepted
- Date: 2026-12-19

## Context

Mestrion migrates agent state between machines. An archive must be self-describing, streamable without a server, inspectable by maintainers, and safe to parse even when it comes from an untrusted source. The payload shape will change as agents add state formats, so the archive needs an explicit format version and a compatibility policy.

## Decision

Use a gzip-compressed tar archive with PAX headers. The first required entry is `mestrion-backup.json`, a manifest containing:

- `format`: the literal `mestrion-backup/v1`
- `mestrion_version`, `created_at`, optional `hostname`
- `include_auth` and `encrypted` flags
- per-agent summaries (`id`, `name`, `files`, `bytes`) and totals

All restored content lives under the `files/` entry prefix and is written relative to the destination home. Optional age encryption wraps the entire `tar.gz` stream and is detected by its file header.

The archive format identifier is part of the contract. Restore rejects a manifest with an unexpected or missing format, unexpected entry paths, duplicate file entries, unsupported tar entry types, and unsafe paths or symlink targets. A future incompatible layout must use a new format identifier (for example `mestrion-backup/v2`) and keep explicit support and tests for `v1` archives; existing archives must never be silently reinterpreted under new rules.

## Consequences

- Archives work with standard tools and can be inspected without starting an agent.
- The manifest is read through the normal tar scan; restore and inspect share the same validation path.
- Changing field meanings or path layout requires a new format identifier, decoding/migration support, and compatibility fixtures.
- There is no archive-level compression determinism guarantee; timestamps and filesystem metadata are stored from the source state.

## Alternatives considered

- **Zip archive:** convenient listing, but worse streaming behavior and less natural integration with the existing tar-based writer/reader.
- **Opaque single JSON bundle:** simple schema, but unsuitable for large histories and databases.
- **SQLite as the archive:** good random access, but adds a database dependency and makes manual inspection harder.
- **Unversioned tar layout:** smaller initial code, but unsafe to evolve and impossible to reject incompatible input confidently.

## References

- `internal/backup/backup.go`
- `internal/backup/restore.go`
- `docs/backup.md`
