<#
.SYNOPSIS
Builds KalyxDNS.exe and the NSIS setup package.

.DESCRIPTION
Builds the Windows GUI executable, compiles installer\KalyxDNS.nsi with NSIS 3.x,
and writes web\downloads\SHA256SUMS.txt. NSIS is discovered on PATH or under
.tools\nsis\nsis-3.11\makensis.exe. Use -DownloadNsis to fetch the pinned NSIS
portable archive when it is missing.

.PARAMETER Go
Go executable name or full path. Defaults to "go".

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
    [string]$Nsis = '',
    [switch]$SkipAppBuild,
    [switch]$DownloadNsis
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$version = '1.0.0'
$setupName = "KalyxDNS-Setup-$version.exe"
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
    throw 'NSIS 3.x (makensis.exe) was not found. Install NSIS or run this script with -DownloadNsis.'
}
$makensis = Resolve-Executable -Candidate $makensis -DisplayName 'NSIS makensis.exe'

$downloadDir = Join-Path $root 'web\downloads'
New-Item -ItemType Directory -Path $downloadDir -Force | Out-Null

Push-Location (Join-Path $root 'installer')
try {
    & $makensis /V2 /INPUTCHARSET UTF8 'KalyxDNS.nsi'
    if ($LASTEXITCODE -ne 0) {
        throw "NSIS build failed (exit code $LASTEXITCODE)."
    }
}
finally {
    Pop-Location
}

$setupPath = Join-Path $downloadDir $setupName
if (-not (Test-Path -LiteralPath $setupPath)) {
    throw "Setup output was not created: $setupPath"
}
$hash = (Get-FileHash -LiteralPath $setupPath -Algorithm SHA256).Hash.ToLowerInvariant()
$size = (Get-Item -LiteralPath $setupPath).Length
$sumsPath = Join-Path $downloadDir 'SHA256SUMS.txt'
Set-Content -LiteralPath $sumsPath -Value ("$hash  $setupName") -Encoding Ascii

Write-Host ''
Write-Host "Setup:  $setupPath"
Write-Host "Size:   $size bytes"
Write-Host "SHA256: $hash"
Write-Host "Wrote:  $sumsPath"
Write-Host 'Update the SHA-256 shown on web\index.html and the release hash in README.md before publishing.'
