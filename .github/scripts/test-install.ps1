param(
    [Parameter(Mandatory = $true)]
    [string]$BinaryPath,
    [string]$InstallerPath = (Join-Path $PSScriptRoot "../../install.ps1")
)

$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "../..")).Path
$temporary = Join-Path ([System.IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString())
$version = "9.8.7"
$tag = "v$version"
$architecture = switch ([System.Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture) {
    "X64" { "amd64" }
    "Arm64" { "arm64" }
    default { throw "Unsupported Windows architecture: $($_)." }
}
$asset = "mestrion_${version}_windows_${architecture}.zip"
$checksums = "mestrion_${version}_checksums.txt"
$dist = Join-Path $temporary "dist"
$package = Join-Path $temporary "mestrion"
$installDir = Join-Path $temporary "install"
$existingAliasDir = Join-Path $temporary "existing-alias"
$originalUserPath = [Environment]::GetEnvironmentVariable("Path", "User")

function Invoke-WebRequest {
    param(
        [string]$Uri,
        [string]$OutFile
    )

    $name = [System.IO.Path]::GetFileName(([uri]$Uri).AbsolutePath)
    $source = Join-Path $dist $name
    if (-not (Test-Path $source -PathType Leaf)) {
        throw "Unexpected download requested: $Uri"
    }
    Copy-Item -LiteralPath $source -Destination $OutFile
}

try {
    $null = New-Item -ItemType Directory -Path $package -Force
    $null = New-Item -ItemType Directory -Path $dist -Force
    Copy-Item -LiteralPath $BinaryPath -Destination (Join-Path $package "mestrion.exe")
    Copy-Item -LiteralPath (Join-Path $root "LICENSE") -Destination $package
    Copy-Item -LiteralPath (Join-Path $root "README.md") -Destination $package
    Compress-Archive -Path $package -DestinationPath (Join-Path $dist $asset)
    $digest = (Get-FileHash -Path (Join-Path $dist $asset) -Algorithm SHA256).Hash.ToLowerInvariant()
    Set-Content -Path (Join-Path $dist $checksums) -Value "$digest  $asset" -NoNewline

    & $InstallerPath -Version $tag -InstallDir $installDir -Repository "fixture/mestrion"
    $installedBinary = Join-Path $installDir "mestrion.exe"
    if (-not (Test-Path $installedBinary -PathType Leaf)) {
        throw "The installer did not create mestrion.exe."
    }
    $versionOutput = & $installedBinary --version
    if ($LASTEXITCODE -ne 0 -or $versionOutput -notmatch "mestrion(\.exe)? dev") {
        throw "The installed executable failed its --version smoke test: $versionOutput"
    }

    $before = (Get-FileHash -Path $installedBinary -Algorithm SHA256).Hash
    $overwriteBlocked = $false
    try {
        & $InstallerPath -Version $tag -InstallDir $installDir -Repository "fixture/mestrion"
    } catch {
        $overwriteBlocked = $true
    }
    if (-not $overwriteBlocked) {
        throw "The installer unexpectedly replaced an existing installation without -Force."
    }
    if ((Get-FileHash -Path $installedBinary -Algorithm SHA256).Hash -ne $before) {
        throw "The existing installation changed after an update without -Force."
    }

    & $InstallerPath -Version $tag -InstallDir $installDir -Repository "fixture/mestrion" -Force

    $null = New-Item -ItemType Directory -Path $existingAliasDir -Force
    $aliasPath = Join-Path $existingAliasDir "msn.exe"
    Set-Content -Path $aliasPath -Value "existing command"
    & $InstallerPath -Version $tag -InstallDir $existingAliasDir -Repository "fixture/mestrion"
    if ((Get-Content -Raw -Path $aliasPath).TrimEnd() -ne "existing command") {
        throw "The installer modified a pre-existing msn.exe command."
    }

    Set-Content -Path (Join-Path $dist $checksums) -Value "$('0' * 64)  $asset" -NoNewline
    $badChecksumDir = Join-Path $temporary "bad-checksum"
    $checksumRejected = $false
    try {
        & $InstallerPath -Version $tag -InstallDir $badChecksumDir -Repository "fixture/mestrion"
    } catch {
        $checksumRejected = $true
    }
    if (-not $checksumRejected -or (Test-Path (Join-Path $badChecksumDir "mestrion.exe"))) {
        throw "The installer did not reject an archive with a mismatched checksum."
    }

    Write-Host "Windows installer install/update smoke tests passed."
} finally {
    [Environment]::SetEnvironmentVariable("Path", $originalUserPath, "User")
    Remove-Item -LiteralPath $temporary -Recurse -Force -ErrorAction SilentlyContinue
}
