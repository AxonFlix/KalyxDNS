<#
.SYNOPSIS
Updates the release metadata in web/index.html after a GitHub Release is published.

.DESCRIPTION
The site keeps stable data-release-* markers on the version, file name, size, SHA-256
digest, verification command and GitHub release URLs. This script updates those values
for a new release, so the static page does not need manual editing for each version.

.PARAMETER Version
Version without the leading "v", for example 1.0.0.

.PARAMETER Tag
Release tag, for example v1.0.0.

.PARAMETER SizeBytes
Exact size of the versioned setup file in bytes.

.PARAMETER Sha256
SHA-256 digest of the versioned setup file.

.PARAMETER IndexPath
Optional override for the site index file.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$Version,
    [Parameter(Mandatory = $true)][string]$Tag,
    [Parameter(Mandatory = $true)][long]$SizeBytes,
    [Parameter(Mandatory = $true)][string]$Sha256,
    [string]$IndexPath = ''
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$repoSlug = 'AxonFlix/KalyxDNS'

if ($Version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$') {
    throw "Version must use MAJOR.MINOR.PATCH form without a leading 'v': $Version"
}
if ($Tag -ne "v$Version") {
    throw "Tag must match v$Version (got '$Tag')."
}
if ($SizeBytes -le 0) {
    throw 'SizeBytes must be positive.'
}
if ($Sha256 -notmatch '^[0-9a-fA-F]{64}$') {
    throw 'Sha256 must be a 64-character hexadecimal SHA-256 digest.'
}
if (-not $IndexPath) {
    $IndexPath = Join-Path $root 'web\index.html'
}
$IndexPath = (Resolve-Path -LiteralPath $IndexPath).Path
$html = [System.IO.File]::ReadAllText($IndexPath, [System.Text.Encoding]::UTF8)

$fileName = "KalyxDNS-Setup-$Version.exe"
$downloadUrl = "https://github.com/$repoSlug/releases/download/$Tag/$fileName"
$checksumUrl = "https://github.com/$repoSlug/releases/download/$Tag/SHA256SUMS.txt"
$shaLower = $Sha256.ToLowerInvariant()
$invariant = [System.Globalization.CultureInfo]::InvariantCulture
$mbText = ($SizeBytes / 1MB).ToString('0.0', $invariant).Replace('.', ',') + ' MB'
$verifyCommand = "Get-FileHash .\$fileName -Algorithm SHA256"

function Set-TextContent {
    param(
        [string]$Source,
        [string]$TagName,
        [string]$Attribute,
        [string]$Value
    )
    $pattern = '(?is)(<' + [regex]::Escape($TagName) + '\b[^>]*\b' +
        [regex]::Escape($Attribute) + '\b[^>]*>)[^<]*(</' + [regex]::Escape($TagName) + '>)'
    $matches = [regex]::Matches($Source, $pattern)
    if ($matches.Count -eq 0) {
        throw "No <$TagName $Attribute> element was found in the site page."
    }
    $encoded = [System.Net.WebUtility]::HtmlEncode($Value)
    $updated = [regex]::Replace($Source, $pattern, '${1}' + $encoded + '${2}')
    return @{ Html = $updated; Count = $matches.Count }
}

function Set-HrefForAttribute {
    param(
        [string]$Source,
        [string]$MarkerAttribute,
        [string]$Url
    )
    $pattern = '(?is)(<a\b(?=[^>]*\b' + [regex]::Escape($MarkerAttribute) +
        '\b)[^>]*?\bhref=")[^"]*(")'
    $matches = [regex]::Matches($Source, $pattern)
    if ($matches.Count -eq 0) {
        throw "No anchor with $MarkerAttribute was found in the site page."
    }
    $encoded = [System.Net.WebUtility]::HtmlEncode($Url)
    $updated = [regex]::Replace($Source, $pattern, '${1}' + $encoded + '${2}')
    return @{ Html = $updated; Count = $matches.Count }
}

$versionResult = Set-TextContent -Source $html -TagName 'span' -Attribute 'data-release-version' -Value $Version
$html = $versionResult.Html
$fileNameResult = Set-TextContent -Source $html -TagName 'p' -Attribute 'data-release-filename' -Value $fileName
$html = $fileNameResult.Html
$sizeResult = Set-TextContent -Source $html -TagName 'span' -Attribute 'data-release-size' -Value $mbText
$html = $sizeResult.Html
$hashResult = Set-TextContent -Source $html -TagName 'code' -Attribute 'data-release-sha256' -Value $shaLower
$html = $hashResult.Html
$commandResult = Set-TextContent -Source $html -TagName 'code' -Attribute 'data-release-verify-command' -Value $verifyCommand
$html = $commandResult.Html
$downloadResult = Set-HrefForAttribute -Source $html -MarkerAttribute 'data-release-download-url' -Url $downloadUrl
$html = $downloadResult.Html
$checksumResult = Set-HrefForAttribute -Source $html -MarkerAttribute 'data-release-checksum-url' -Url $checksumUrl
$html = $checksumResult.Html

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllText($IndexPath, $html, $utf8NoBom)

Write-Host "Updated site release metadata: $IndexPath"
Write-Host "Version: $Version"
Write-Host "File: $fileName ($mbText)"
Write-Host "SHA-256: $shaLower"
Write-Host "Version markers: $($versionResult.Count)"
Write-Host "Download links: $($downloadResult.Count)"
Write-Host "Checksum links: $($checksumResult.Count)"
