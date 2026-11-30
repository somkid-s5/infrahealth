[CmdletBinding()]
param(
    [ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+$')]
    [string] $Version = "1.1.1",
    [string] $GoBinary = "",
    [string] $WebView2Bootstrapper = "",
    [string] $Makensis = "",
    [string] $PublishDirectory = "dist",
    [switch] $SkipDesktopBuild,
    [string] $SignerScript = "",
    [switch] $RequireSignature
)
$ErrorActionPreference = "Stop"
if ($RequireSignature -and [string]::IsNullOrWhiteSpace($SignerScript)) { throw "A signing script is required for a signed release" }
if (-not [string]::IsNullOrWhiteSpace($SignerScript)) {
    $SignerScript = (Resolve-Path -LiteralPath $SignerScript -ErrorAction Stop).Path
    if (-not (Test-Path -LiteralPath $SignerScript -PathType Leaf)) { throw "Signing script must be a file" }
}

function Invoke-ReleaseSign([string] $ArtifactPath) {
    if ([string]::IsNullOrWhiteSpace($SignerScript)) { return }
    & $SignerScript -ArtifactPath $ArtifactPath
    if ((Get-AuthenticodeSignature -LiteralPath $ArtifactPath).Status -ne "Valid") {
        throw "Authenticode signature could not be verified: $ArtifactPath"
    }
}
$repositoryRoot = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot "..\.."))
$publishRoot = [IO.Path]::GetFullPath((Join-Path $repositoryRoot $PublishDirectory))
if (-not $publishRoot.StartsWith($repositoryRoot + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) { throw "Publish directory must stay inside the repository" }
$releaseRoot = Join-Path $publishRoot "release"
if (-not $SkipDesktopBuild) {
    & (Join-Path $PSScriptRoot "build-desktop.ps1") -Version $Version -GoBinary $GoBinary -WebView2Bootstrapper $WebView2Bootstrapper -PublishDirectory $PublishDirectory
}
$manifest = Get-Content -LiteralPath (Join-Path $releaseRoot "release.json") -Raw | ConvertFrom-Json
if ($manifest.version -ne $Version -or $manifest.uiMode -ne "production") { throw "Release version or UI mode does not match the requested package" }
& (Join-Path $PSScriptRoot "validate-release.ps1") -ArtifactDirectory $releaseRoot
if ($LASTEXITCODE -ne 0) { throw "Production payload validation failed" }
if ([string]::IsNullOrWhiteSpace($Makensis)) {
    $localCompiler = Join-Path $repositoryRoot ".tooling\nsis\nsis-3.12\makensis.exe"
    if (Test-Path -LiteralPath $localCompiler) { $Makensis = $localCompiler }
    else { $Makensis = (Get-Command makensis -ErrorAction Stop).Source }
}
Invoke-ReleaseSign (Join-Path $releaseRoot "infrahealth.exe")
& $Makensis "/DBUILD_ROOT=$releaseRoot" "/DAPP_VERSION=$Version" "/DAPP_VERSION_NUM=$Version.0" (Join-Path $PSScriptRoot "installer.nsi")
if ($LASTEXITCODE -ne 0) { throw "NSIS compilation failed" }
Invoke-ReleaseSign (Join-Path $releaseRoot "InfraHealth-Public-$Version-x64-setup.exe")
Copy-Item -LiteralPath (Join-Path $repositoryRoot "docs\release\README.md") -Destination (Join-Path $releaseRoot "README.txt") -Force
$checksums = Get-ChildItem -LiteralPath $releaseRoot -File | Where-Object Name -ne "SHA256SUMS.txt" | Sort-Object Name | ForEach-Object { (Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash + "  " + $_.Name }
$checksums | Set-Content -LiteralPath (Join-Path $releaseRoot "SHA256SUMS.txt") -Encoding UTF8
& (Join-Path $PSScriptRoot "validate-release.ps1") -ArtifactDirectory $releaseRoot -RequireSignature:$RequireSignature
if ($LASTEXITCODE -ne 0) { throw "Release package validation failed" }
$zipPath = Join-Path $publishRoot "InfraHealth-Public-$Version-x64.zip"
Compress-Archive -Path (Join-Path $releaseRoot "*") -DestinationPath $zipPath -Force
Get-FileHash -LiteralPath $zipPath -Algorithm SHA256
Write-Host "Windows release package: $zipPath"
