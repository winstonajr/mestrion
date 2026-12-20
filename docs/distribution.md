# Package managers and installers

The repository includes installation manifests for Homebrew (`packaging/homebrew/mestrion.rb`), Scoop (`packaging/scoop/mestrion.json`), and Arch Linux (`packaging/aur/PKGBUILD`). These currently describe release `0.2.0`; the release workflow renders versioned manifests from the actual checksums for each new release.

Before publishing, release CI validates the six platform archives and their SHA-256 checksums, then runs `--version` on the archive matching the runner. CI also exercises the shell installer with local fixtures and the PowerShell installer on a Windows runner, including checksum rejection, update protection, and preserving an existing `msn` command.

The Homebrew formula installs both `mestrion` and `msn`. Scoop exposes `msn` as an additional shim. The AUR package creates `/usr/bin/msn` as a symlink.

Windows users can install the latest release from PowerShell:

```powershell
irm https://raw.githubusercontent.com/winstonajr/mestrion/main/install.ps1 | iex
```

Or select a version and destination:

```powershell
.\install.ps1 -Version v0.2.0 -InstallDir "$env:LOCALAPPDATA\Programs\Mestrion"
```

The script verifies the release SHA-256 before extraction, refuses to replace an existing `mestrion.exe` unless `-Force` is supplied, adds the install directory to the current user's PATH, and skips the `msn.exe` alias if a command with that name already exists.

Self-update is disabled when Mestrion detects a Homebrew, Scoop, winget, system package-manager, source-build, or Go-install location. `mestrion update` reports the command to update that installation instead of overwriting the managed binary.

The Homebrew formula is ready to copy into a `homebrew-tap` repository. Publishing that tap and adding it to the formula's installation instructions require maintainer setup outside this repository.
