<#
.SYNOPSIS
Builds KalyxDNS.exe, the NSIS setup package and release checksums.

.DESCRIPTION
Builds the Windows GUI executable, compiles installer\KalyxDNS.nsi with NSIS 3.x,
and writes versioned release artifacts under dist\:
  KalyxDNS-Setup-<version>.exe
  KalyxDNS-Setup.exe (stable download alias)
  KalyxDNS-<version>.exe (portable executable)
  SHA256SUMS.txt
NSIS is discovered on PATH, under .tools\nsis\nsis-3.11\makensis.exe or in the standard
Program Files installation directory. Use -DownloadNsis to fetch the pinned NSIS portable
archive when it is missing.

.PARAMETER Go
Go executable name or full path. Defaults to "go".

.PARAMETER Version
Release version in MAJOR.MINOR.PATCH form, without a leading "v". Defaults to "1.0.0".

.PARAMETER Nsis
Full path to makensis.exe. Defaults to auto-discovery.

.PARAMETER SkipAppBuild
Compile the installer using the existing KalyxDNS.exe without rebuilding it.

.PARAMETER DownloadNsis
Download the pinned NSIS 3.11 archive into .tools\nsis when makensis.exe is missing.
#>
[CmdletBinding()]
param(
    [string]$Go = 'go',
    [string]$Version = '1.0.0',
    [string]$Nsis = '',
    [switch]$SkipAppBuild,
    [switch]$DownloadNsis
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
if ($Version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$') {
    throw "Version must use MAJOR.MINOR.PATCH form without a leading 'v': $Version"
}
$versionNumeric = "$Version.0"
$setupName = "KalyxDNS-Setup-$Version.exe"
$setupAliasName = 'KalyxDNS-Setup.exe'
$portableName = "KalyxDNS-$Version.exe"
$sumsName = 'SHA256SUMS.txt'
$nsisUrl = 'https://sourceforge.net/projects/nsis/files/NSIS%203/3.11/nsis-3.11.zip/download'

function Resolve-Executable {
    param([string]$Candidate, [string]$DisplayName)
    if (-not $Candidate) {
        throw "$DisplayName path is empty."
    }
    if (Test-Path -LiteralPath $Candidate -PathType Leaf) {
        return (Resolve-Path -LiteralPath $Candidate).Path
    }
    $command = Get-Command $Candidate -ErrorAction SilentlyContinue
    if ($command) {
        return $command.Source
    }
    throw "$DisplayName was not found: $Candidate"
}

if (-not $SkipAppBuild) {
    $goExe = Resolve-Executable -Candidate $Go -DisplayName 'Go'
    Push-Location $root
    try {
        & $goExe build -trimpath -ldflags '-s -w -H=windowsgui' -o 'KalyxDNS.exe' ./cmd/kalyxdns
        if ($LASTEXITCODE -ne 0) {
            throw "Go build failed (exit code $LASTEXITCODE)."
        }
    }
    finally {
        Pop-Location
    }
}

$makensis = $Nsis
if (-not $makensis) {
    $makensis = Get-Command 'makensis.exe' -ErrorAction SilentlyContinue | Select-Object -First 1 -ExpandProperty Source
}
if (-not $makensis) {
    $localNsis = Join-Path $root '.tools\nsis\nsis-3.11\makensis.exe'
    if (Test-Path -LiteralPath $localNsis) {
        $makensis = (Resolve-Path -LiteralPath $localNsis).Path
    }
}
if (-not $makensis -and $DownloadNsis) {
    $downloadDir = Join-Path $root '.tools\downloads'
    $zipPath = Join-Path $downloadDir 'nsis-3.11.zip'
    New-Item -ItemType Directory -Path $downloadDir -Force | Out-Null
    Write-Host "Downloading NSIS: $nsisUrl"
    Invoke-WebRequest -Uri $nsisUrl -OutFile $zipPath -UseBasicParsing
    Expand-Archive -LiteralPath $zipPath -DestinationPath (Join-Path $root '.tools\nsis') -Force
    $localNsis = Join-Path $root '.tools\nsis\nsis-3.11\makensis.exe'
    if (Test-Path -LiteralPath $localNsis) {
        $makensis = (Resolve-Path -LiteralPath $localNsis).Path
    }
}
if (-not $makensis) {
    $nsisRoots = @(
        [Environment]::GetFolderPath('ProgramFilesX86'),
        [Environment]::GetFolderPath('ProgramFiles')
    ) | Where-Object { $_ }
    foreach ($nsisRoot in $nsisRoots) {
        $candidate = Join-Path $nsisRoot 'NSIS\makensis.exe'
        if (Test-Path -LiteralPath $candidate) {
            $makensis = (Resolve-Path -LiteralPath $candidate).Path
            break
        }
    }
}
if (-not $makensis) {
    throw 'NSIS 3.x (makensis.exe) was not found. Install NSIS or run this script with -DownloadNsis.'
}
$makensis = Resolve-Executable -Candidate $makensis -DisplayName 'NSIS makensis.exe'

$distDir = Join-Path $root 'dist'
New-Item -ItemType Directory -Path $distDir -Force | Out-Null
foreach ($artifact in @($setupName, $setupAliasName, $portableName, $sumsName)) {
    $stale = Join-Path $distDir $artifact
    if (Test-Path -LiteralPath $stale) {
        Remove-Item -LiteralPath $stale -Force
    }
}

$setupPath = Join-Path $distDir $setupName
$setupAliasPath = Join-Path $distDir $setupAliasName
$portablePath = Join-Path $distDir $portableName
$sumsPath = Join-Path $distDir $sumsName

Push-Location (Join-Path $root 'installer')
try {
    & $makensis /V2 /INPUTCHARSET UTF8 "/DVERSION=$Version" "/DVERSION_NUMERIC=$versionNumeric" 'KalyxDNS.nsi'
    if ($LASTEXITCODE -ne 0) {
        throw "NSIS build failed (exit code $LASTEXITCODE)."
    }
}
finally {
    Pop-Location
}

if (-not (Test-Path -LiteralPath $setupPath)) {
    throw "Setup output was not created: $setupPath"
}

Copy-Item -LiteralPath (Join-Path $root 'KalyxDNS.exe') -Destination $portablePath -Force
Copy-Item -LiteralPath $setupPath -Destination $setupAliasPath -Force

$sums = @()
foreach ($artifact in @(
    @{ Name = $setupName; Path = $setupPath },
    @{ Name = $setupAliasName; Path = $setupAliasPath },
    @{ Name = $portableName; Path = $portablePath }
)) {
    $hash = (Get-FileHash -LiteralPath $artifact.Path -Algorithm SHA256).Hash.ToLowerInvariant()
    $sums += "$hash  $($artifact.Name)"
}
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllText($sumsPath, (($sums -join "`n") + "`n"), $utf8NoBom)

$setupHash = (Get-FileHash -LiteralPath $setupPath -Algorithm SHA256).Hash.ToLowerInvariant()
$size = (Get-Item -LiteralPath $setupPath).Length
Write-Host ''
Write-Host "Version:   $Version"
Write-Host "Setup:     $setupPath"
Write-Host "Alias:     $setupAliasPath"
Write-Host "Portable:  $portablePath"
Write-Host "Size:      $size bytes"
Write-Host "SHA256:    $setupHash"
Write-Host "Checksums: $sumsPath"
Write-Host 'Use the release workflow or update_site_release.ps1 to publish these values.'
