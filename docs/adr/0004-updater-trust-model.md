# ADR 0004: Updater trust model and rollback

- Status: Accepted
- Date: 2026-12-19

## Context

Self-updating an executable is a supply-chain boundary: the download endpoint, release metadata, archive contents, and the replacement step can all cause code execution or a broken installation. Package-manager installs should be updated by their package manager, and local or source builds should not silently replace themselves.

## Decision

Limit updates to published Mestrion releases and make each step explicit:

1. **Release selection:** fetch release metadata from `api.github.com`; the stable channel uses the latest stable release, while the opt-in beta channel (flag or `MESTRION_UPDATE_CHANNEL`) may select a published prerelease. Validate the tag and compare versions according to channel rules; prerelease or development builds do not self-update.
2. **Managed install detection:** inspect the executable path (including resolved symlinks) and build source. Homebrew, Scoop, winget, `/usr/bin` (system/AUR) paths, `go install` locations, and source builds are not overwritten; return installer-specific guidance instead. `make` builds set `version.Source=source`.
3. **Transport and host restrictions:** allow HTTPS only to approved GitHub hosts (`github.com` and `*.githubusercontent.com`) and restrict asset URLs to the expected release/tag/asset path with no userinfo, query, or fragment. Redirects are limited and must stay on approved HTTPS hosts. Response, metadata, checksum, archive, and binary sizes are bounded.
4. **Integrity check:** require the release archive and its checksums asset. Reject duplicate checksum entries for the target, require a syntactically valid 32-byte SHA-256 digest, and compare it with the downloaded archive before extraction.
5. **Extraction:** read only the expected executable member, reject duplicate, missing, empty, truncated, oversized, or non-regular entries, and never extract arbitrary paths or symlinks to disk.
6. **Replacement and rollback:** write a temporary executable beside the current binary, preserve its permission bits, sync and close it, move the old executable aside, install the new one, and run the new executable with `--version` under a 15-second timeout. If verification or installation fails, restore the previous binary. Temporary files are removed on exit.

The current trust anchor is TLS plus the SHA-256 checksum published in the same GitHub release. Signing and provenance attestation should strengthen this chain without bypassing checksum, host, and rollback rules. Update behavior is documented in `docs/security.md` and `docs/distribution.md`.

## Consequences

- Users of package managers and source builds update through their own tooling, so Mestrion never fights package ownership.
- An attacker who controls the GitHub release and checksum could still serve malicious bytes; independent signing/provenance is a future hardening step.
- A successful update requires write permission beside the executable; read-only system locations fail with an error rather than escalating privileges.
- Each platform archive must contain the expected executable member (`mestrion/mestrion` on Unix, `mestrion/mestrion.exe` on Windows) and a matching checksums asset.
- The startup background check respects `MESTRION_NO_UPDATE` and skips itself for managed installs.

## Alternatives considered

- **Overwrite the executable in place:** risks leaving a corrupt binary if writing or verification fails.
- **Trust the release API without a checksum:** easier, but loses integrity checking for partial/corrupted downloads and cannot detect a mismatched asset from the release.
- **Auto-escalate with sudo:** expands the attack surface and conflicts with system package-manager ownership.
- **Rewrite package-manager binaries:** bypasses package databases and signatures, causing drift on the next upgrade.

## References

- `internal/updater/updater.go`
- `internal/cli/update.go`
- `internal/version/version.go`
- `docs/security.md`
- `docs/distribution.md`
