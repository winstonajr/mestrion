# Package managers and installers

Each GitHub release contains six platform archives and a SHA-256 checksum file. The `install.sh` and `install.ps1` scripts stay in the repository and are used from `main`; they are not duplicated as release assets.

The repository also includes package-manager templates for Homebrew (`packaging/homebrew/mestrion.rb`), Scoop (`packaging/scoop/mestrion.json`), and Arch Linux (`packaging/aur/PKGBUILD`). To render versioned manifests from release files, download the archives and checksum file into `dist/`, then run:

```sh
python3 .github/scripts/generate-packages.py <version>
```

The generated manifests are maintainer files and are not attached to GitHub releases. The Homebrew formula installs both `mestrion` and `msn`; Scoop exposes `msn` as an additional shim; the AUR package creates `/usr/bin/msn` as a symlink.

Windows users can install the latest release from PowerShell:

```powershell
irm https://raw.githubusercontent.com/winstonajr/mestrion/main/install.ps1 | iex
```

Or select a version and destination:

```powershell
.\install.ps1 -Version v0.2.0 -InstallDir "$env:LOCALAPPDATA\Programs\Mestrion"
```

The script verifies the release SHA-256 before extraction, refuses to replace an existing `mestrion.exe` unless `-Force` is supplied, adds the install directory to the current user's PATH, and skips the `msn.exe` alias if a command with that name already exists.

The Homebrew formula is ready to copy into a `homebrew-tap` repository. Publishing that tap and adding it to the formula's installation instructions require maintainer setup outside this repository.
