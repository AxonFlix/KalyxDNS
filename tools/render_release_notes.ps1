<#
.SYNOPSIS
Builds the GitHub Release body from a fixed summary template and version-specific notes.

.DESCRIPTION
The summary template supplies the fixed top block (logo, title, links, badges, download
link and current installer metadata). The version-specific notes file supplies only
the bilingual "Neler Yeni (TR)" and "What's New (EN)" sections. The root README is
never read or embedded.

.PARAMETER NotesPath
Path to .github/release-notes/<tag>.md.

.PARAMETER OutputPath
Path of the Markdown file to write.

.PARAMETER Version
Version without the leading "v", for example 1.0.0.

.PARAMETER Tag
Release tag, for example v1.0.0.

.PARAMETER SetupBytes
Exact size of the versioned NSIS setup file in bytes.

.PARAMETER SetupSha256
SHA-256 digest of the versioned NSIS setup file.

.PARAMETER TemplatePath
Optional override for the fixed summary template.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$NotesPath,
    [Parameter(Mandatory = $true)][string]$OutputPath,
    [Parameter(Mandatory = $true)][string]$Version,
    [Parameter(Mandatory = $true)][string]$Tag,
    [Parameter(Mandatory = $true)][long]$SetupBytes,
    [Parameter(Mandatory = $true)][string]$SetupSha256,
    [string]$TemplatePath = ''
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot

if ($Version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$') {
    throw "Version must use MAJOR.MINOR.PATCH form without a leading 'v': $Version"
}
if ($Tag -ne "v$Version") {
    throw "Tag must match v$Version (got '$Tag')."
}
if ($SetupBytes -le 0) {
    throw "SetupBytes must be positive."
}
if ($SetupSha256 -notmatch '^[0-9a-fA-F]{64}$') {
    throw "SetupSha256 must be a 64-character hexadecimal SHA-256 digest."
}
if (-not $TemplatePath) {
    $TemplatePath = Join-Path $root '.github\release-notes\summary-template.md'
}

$notesFull = (Resolve-Path -LiteralPath $NotesPath).Path
$templateFull = (Resolve-Path -LiteralPath $TemplatePath).Path
$notes = [System.IO.File]::ReadAllText($notesFull, [System.Text.Encoding]::UTF8).Trim()
$summary = [System.IO.File]::ReadAllText($templateFull, [System.Text.Encoding]::UTF8).Trim()

if (-not $notes) {
    throw "Release notes file is empty: $NotesPath"
}
if ($notes -match '(?m)^#{1,2}[ \t]+\S') {
    throw "Release notes must not contain level-1 or level-2 headings: $NotesPath"
}

$headings = @(
    [regex]::Matches($notes, '(?m)^###[ \t]+(.+?)[ \t]*$') |
        ForEach-Object { $_.Groups[1].Value.Trim() }
)
$expectedHeadings = @('Neler Yeni (TR)', "What's New (EN)")
if ($headings.Count -ne $expectedHeadings.Count -or
    $headings[0] -ne $expectedHeadings[0] -or
    $headings[1] -ne $expectedHeadings[1]) {
    throw ("Release notes must contain exactly these level-3 headings in order: " +
        "'### Neler Yeni (TR)', '### What's New (EN)'. Found: " + ($headings -join ' | '))
}
if ($summary -match '(?m)^#{2,3}[ \t]+\S') {
    throw 'The summary template must not contain level-2 or level-3 headings; those come from the version notes file.'
}

$setupName = "KalyxDNS-Setup-$Version.exe"
$repoSlug = 'AxonFlix/KalyxDNS'
$logoUrl = "https://raw.githubusercontent.com/$repoSlug/$Tag/assets/logo.png"
$downloadUrl = "https://github.com/$repoSlug/releases/download/$Tag/$setupName"
$invariant = [System.Globalization.CultureInfo]::InvariantCulture
$bytesText = $SetupBytes.ToString('N0', $invariant).Replace(',', '.')
$mbText = ($SetupBytes / 1MB).ToString('0.0', $invariant).Replace('.', ',')
$setupSize = "$bytesText bayt ($mbText MB)"

$tokens = @{
    '@@VERSION@@'         = $Version
    '@@SETUP_NAME@@'      = $setupName
    '@@SETUP_SIZE@@'      = $setupSize
    '@@SETUP_SHA256@@'    = $SetupSha256.ToLowerInvariant()
    '@@DOWNLOAD_URL@@'    = $downloadUrl
    '@@LOGO_URL@@'        = $logoUrl
}
foreach ($key in $tokens.Keys) {
    if (-not $summary.Contains($key)) {
        throw "Summary template is missing required placeholder $key."
    }
    $summary = $summary.Replace($key, $tokens[$key])
}

# Leave a blank Markdown block boundary between the HTML summary and the notes.
$combined = $summary.TrimEnd() + "`n`n" + $notes + "`n"
$leftover = [regex]::Match($combined, '@@[A-Z0-9_]+@@')
if ($leftover.Success) {
    throw "Unresolved release-note placeholder: $($leftover.Value)"
}

$outputFull = [System.IO.Path]::GetFullPath($OutputPath)
$outputDir = Split-Path -Parent $outputFull
if ($outputDir -and -not (Test-Path -LiteralPath $outputDir)) {
    New-Item -ItemType Directory -Path $outputDir -Force | Out-Null
}
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllText($outputFull, $combined, $utf8NoBom)

Write-Host "Release notes written: $outputFull"
Write-Host "Version: $Version"
Write-Host "Setup: $setupName"
Write-Host "Size: $setupSize"
Write-Host "SHA-256: $($SetupSha256.ToLowerInvariant())"
