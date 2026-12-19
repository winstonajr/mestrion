[CmdletBinding()]
param(
    [string]$Version = $env:MESTRION_VERSION,
    [string]$InstallDir = (Join-Path $env:LOCALAPPDATA "Programs\Mestrion"),
    [string]$Repository = "winstonajr/mestrion",
    [switch]$Force
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($Version)) {
    $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repository/releases/latest"
    $Version = $release.tag_name
}
if ($Version -notmatch '^v?\d+\.\d+\.\d+$') {
    throw "Invalid version '$Version'. Use vX.Y.Z."
}
$Version = $Version.TrimStart('v')

$architecture = switch ([System.Runtime.InteropServices.RuntimeInformation]::ProcessArchitecture) {
    "X64" { "amd64" }
    "Arm64" { "arm64" }
    default { throw "Unsupported Windows architecture: $($_)." }
}

$tag = "v$Version"
$asset = "mestrion_${Version}_windows_${architecture}.zip"
$checksums = "mestrion_${Version}_checksums.txt"
$baseUrl = "https://github.com/$Repository/releases/download/$tag"
$temporary = Join-Path ([System.IO.Path]::GetTempPath()) ([System.Guid]::NewGuid().ToString())
$null = New-Item -ItemType Directory -Path $temporary
try {
    $archivePath = Join-Path $temporary $asset
    $checksumsPath = Join-Path $temporary $checksums
    Invoke-WebRequest -Uri "$baseUrl/$asset" -OutFile $archivePath
    Invoke-WebRequest -Uri "$baseUrl/$checksums" -OutFile $checksumsPath

    $expectedLine = Get-Content $checksumsPath | Where-Object { $_ -match "\s+$([regex]::Escape($asset))$" } | Select-Object -First 1
    if (-not $expectedLine -or $expectedLine -notmatch '^([0-9a-fA-F]{64})\s+') {
        throw "Checksum for $asset was not found in $checksums."
    }
    $expected = $Matches[1].ToLowerInvariant()
    $actual = (Get-FileHash -Path $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $expected) {
        throw "SHA-256 mismatch for $asset. Expected $expected, got $actual."
    }

    $extracted = Join-Path $temporary "extracted"
    Expand-Archive -Path $archivePath -DestinationPath $extracted
    $binary = Join-Path $extracted "mestrion\mestrion.exe"
    if (-not (Test-Path $binary -PathType Leaf)) {
        throw "The release archive does not contain mestrion\mestrion.exe."
    }

    $target = Join-Path $InstallDir "mestrion.exe"
    if ((Test-Path $target) -and -not $Force) {
        throw "$target already exists. Use -Force to replace this Mestrion installation."
    }
    $null = New-Item -ItemType Directory -Force -Path $InstallDir
    Copy-Item -Path $binary -Destination $target -Force:$Force

    $shortTarget = Join-Path $InstallDir "msn.exe"
    $existingShort = Get-Command msn -ErrorAction SilentlyContinue
    if ($existingShort -or (Test-Path $shortTarget)) {
        Write-Warning "A command named msn already exists; the short alias was not changed."
    } else {
        Copy-Item -Path $target -Destination $shortTarget
        Write-Host "Installed msn alias at $shortTarget"
    }

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $pathEntries = @($userPath -split ';' | Where-Object { $_ })
    if ($InstallDir -notin $pathEntries) {
        [Environment]::SetEnvironmentVariable("Path", (($pathEntries + $InstallDir) -join ';'), "User")
        Write-Host "Added $InstallDir to the user PATH. Open a new terminal to use it."
    }
    Write-Host "Mestrion $Version installed at $target"
}
finally {
    Remove-Item -LiteralPath $temporary -Recurse -Force
}
