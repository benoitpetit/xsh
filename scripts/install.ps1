#
# install.ps1 - xsh Installation Script for Windows (PowerShell)
# Usage: iwr -useb https://xsh.devbyben.fr/install | iex
#
# This script downloads and installs xsh automatically on Windows
#

$ErrorActionPreference = "Stop"

# Configuration
$GitGayApi = "https://git.gay/api/v1/repos/starbyte/xsh"
$GitHubApi = "https://api.github.com/repos/benoitpetit/xsh"
$GitGayDownload = "https://git.gay/starbyte/xsh/releases/download"
$GitHubDownload = "https://github.com/benoitpetit/xsh/releases/download"
$BinaryName = "xsh.exe"
$InstallDir = "$env:LOCALAPPDATA\xsh"

# Colors
function Write-Success { param($Message) Write-Host "✅ $Message" -ForegroundColor Green }
function Write-Error { param($Message) Write-Host "❌ $Message" -ForegroundColor Red }
function Write-Info { param($Message) Write-Host "ℹ️  $Message" -ForegroundColor Cyan }
function Write-Warning { param($Message) Write-Host "⚠️  $Message" -ForegroundColor Yellow }

# OS and architecture detection
function Detect-Platform {
    $arch = $env:PROCESSOR_ARCHITECTURE

    switch ($arch) {
        "AMD64" { $script:Arch = "amd64" }
        "ARM64" { $script:Arch = "arm64" }
        default {
            Write-Error "Unsupported architecture: $arch"
            exit 1
        }
    }

    Write-Info "Detected platform: windows-$script:Arch"
}

# Dependency check
function Check-Dependencies {
    # The fallback source is tried later; a GitHub outage must not abort here.
    try {
        $null = Invoke-WebRequest -Uri "https://github.com" -Method HEAD -TimeoutSec 5
    } catch {
        Write-Warning "GitHub is not reachable yet; the git.gay fallback will be tried"
    }
}

function Get-LatestVersionFrom {
    param($Api)

    try {
        $tags = Invoke-RestMethod -Uri "$Api/tags?per_page=100" -TimeoutSec 10
        $versionPattern = '^v?(\d+)\.(\d+)\.(\d+)$'
        $versions = $tags | Where-Object { $_.name -match $versionPattern } |
            ForEach-Object {
                $parts = @($Matches[1], $Matches[2], $Matches[3] | ForEach-Object { [int]$_ })
                [pscustomobject]@{ Name = $_.name; Parts = $parts; Major = $parts[0]; Minor = $parts[1]; Patch = $parts[2] }
            } |
            Sort-Object -Property @{ Expression = { $_.Parts[0] } }, @{ Expression = { $_.Parts[1] } }, @{ Expression = { $_.Parts[2] } } -Descending
        if ($versions.Count -gt 0) { return $versions[0].Name }
    } catch {
        return $null
    }
    return $null
}

# Get latest version
function Get-LatestVersion {
    Write-Info "Fetching latest release..."

    $version = Get-LatestVersionFrom $GitHubApi
    if (-not $version) {
        Write-Warning "GitHub unreachable, falling back to the git.gay mirror"
        $version = Get-LatestVersionFrom $GitGayApi
    }
    if (-not $version) {
        Write-Error "Unable to fetch latest version"
        exit 1
    }

    $script:Version = $version
    Write-Info "Version: $script:Version"
}

function Test-AssetChecksum {
    param($File, $Asset, $Manifest)

    try {
        $line = Get-Content $Manifest | Where-Object { $_ -match "\s$([regex]::Escape($Asset))$" } | Select-Object -First 1
        if (-not $line) {
            Write-Error "No checksum found for $Asset"
            return $false
        }
        $expected = ($line -split '\s+')[0]
        $actual = (Get-FileHash -Path $File -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actual -ne $expected.ToLowerInvariant()) {
            Write-Error "SHA-256 mismatch for $Asset"
            return $false
        }
        Write-Success "SHA-256 verified"
        return $true
    }
}

# Installation
function Install-xsh {
    $assetName = "xsh-windows-$script:Arch.exe"

    if (!(Test-Path $InstallDir)) {
        New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    }

    $tempFile = "$env:TEMP\$BinaryName"
    $manifest = Join-Path $env:TEMP "xsh-checksums-$([guid]::NewGuid().ToString('N')).txt"
    $downloaded = $false

    try {
        foreach ($base in @($GitHubDownload, $GitGayDownload)) {
            $downloadUrl = "$base/$script:Version/$assetName"
            Write-Info "Downloading from: $downloadUrl"
            try {
                Invoke-WebRequest -Uri $downloadUrl -OutFile $tempFile -TimeoutSec 60
                Invoke-WebRequest -Uri "$base/$script:Version/checksums.txt" -OutFile $manifest -TimeoutSec 60
                $downloaded = $true
                break
            } catch {
                Write-Warning "Source unavailable, trying the next one: $_"
            }
        }
        if (-not $downloaded) {
            Write-Error "Download failed from GitHub and git.gay"
            exit 1
        }

        if (-not (Test-AssetChecksum -File $tempFile -Asset $assetName -Manifest $manifest)) {
            Remove-Item -Path $tempFile -ErrorAction SilentlyContinue
            exit 1
        }
    } finally {
        Remove-Item -Path $manifest -ErrorAction SilentlyContinue
    }

    # Move to installation directory
    $installPath = "$InstallDir\$BinaryName"
    Move-Item -Path $tempFile -Destination $installPath -Force

    Write-Success "xsh installed in $installPath"

    # Check if directory is in PATH
    $userPath = [Environment]::GetEnvironmentVariable("PATH", "User")
    if ($userPath -notlike "*$InstallDir*") {
        Write-Info "Adding $InstallDir to user PATH..."
        [Environment]::SetEnvironmentVariable("PATH", "$userPath;$InstallDir", "User")
        Write-Success "PATH updated. Restart PowerShell to use 'xsh'"
    } else {
        Write-Info "Directory is already in PATH"
    }
}

# Welcome message
function Show-Welcome {
    Write-Host ""
    Write-Host "╔══════════════════════════════════════╗" -ForegroundColor Cyan
    Write-Host "║                                      ║" -ForegroundColor Cyan
    Write-Host "║   xsh - Twitter/X CLI Installer      ║" -ForegroundColor Cyan
    Write-Host "║           (Windows/PowerShell)       ║" -ForegroundColor Cyan
    Write-Host "╚══════════════════════════════════════╝" -ForegroundColor Cyan
    Write-Host ""
}

# Post-installation message
function Show-PostInstall {
    Write-Host ""
    Write-Success "Installation complete!"
    Write-Host ""
    Write-Host "Quick commands:"
    Write-Host "  xsh auth login       # Authentication"
    Write-Host "  xsh feed             # Timeline"
    Write-Host "  xsh --help           # Help"
    Write-Host ""
    Write-Host "Documentation: https://git.gay/starbyte/xsh"
    Write-Host ""
    Write-Warning "Restart PowerShell to use 'xsh' if this is the first installation"
    Write-Host ""
}

# Main
Show-Welcome
Check-Dependencies
Detect-Platform
Get-LatestVersion
Install-xsh
Show-PostInstall
