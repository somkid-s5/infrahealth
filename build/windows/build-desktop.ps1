[CmdletBinding()]
param(
    [string] $GoBinary = "",
    [string] $WebView2Bootstrapper = "",
    [string] $OutputDirectory = "",
    [string] $PublishDirectory = "",
    [ValidatePattern('^[0-9]+\.[0-9]+\.[0-9]+$')]
    [string] $Version = "1.0.0"
)

$ErrorActionPreference = "Stop"
$repositoryRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot "..\.."))
$frontendRoot = Join-Path $repositoryRoot "frontend"
$prepareScript = Join-Path $repositoryRoot "build\host\prepare.ps1"
$productionValidator = Join-Path $PSScriptRoot "ArtifactValidation.ps1"
$distDirectory = Join-Path $repositoryRoot "dist"
if (-not [string]::IsNullOrWhiteSpace($PublishDirectory)) {
    $distDirectory = [IO.Path]::GetFullPath((Join-Path $repositoryRoot $PublishDirectory))
    if (-not $distDirectory.StartsWith($repositoryRoot + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) { throw "Publish directory must stay inside the repository" }
}

if ([string]::IsNullOrWhiteSpace($OutputDirectory)) {
    $buildOutputDirectory = Join-Path $repositoryRoot (".tooling\builds\desktop-" + (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
} elseif ([System.IO.Path]::IsPathRooted($OutputDirectory)) {
    $buildOutputDirectory = [System.IO.Path]::GetFullPath($OutputDirectory)
} else {
    $buildOutputDirectory = [System.IO.Path]::GetFullPath((Join-Path $repositoryRoot $OutputDirectory))
}
if (Test-Path -LiteralPath $buildOutputDirectory) {
    if (@(Get-ChildItem -LiteralPath $buildOutputDirectory -Force).Count -gt 0) {
        throw "Build output directory must be empty; refusing to overwrite existing files: $buildOutputDirectory"
    }
} else {
    New-Item -ItemType Directory -Path $buildOutputDirectory -ErrorAction Stop | Out-Null
}

if ([string]::IsNullOrWhiteSpace($GoBinary)) {
    $GoBinary = Join-Path $repositoryRoot ".tooling\go1.27.2\go\bin\go.exe"
}
if (-not (Test-Path -LiteralPath $GoBinary -PathType Leaf)) {
    $GoBinary = "go"
}

function Invoke-Checked([string] $FilePath, [string[]] $ArgumentList) {
    & $FilePath @ArgumentList
    if ($LASTEXITCODE -ne 0) {
        throw "Command failed with exit code $LASTEXITCODE`: $FilePath $($ArgumentList -join ' ')"
    }
}

$actualGoVersion = (& $GoBinary version) -join " "
if ($actualGoVersion -notmatch 'go1\.27\.2\b') {
    throw "Release builds require the pinned Go 1.27.2 toolchain: $actualGoVersion"
}
if ([string]::IsNullOrWhiteSpace($WebView2Bootstrapper)) {
    $localBootstrapper = Join-Path $repositoryRoot ".tooling\release-inputs\WebView2Bootstrapper.exe"
    if (Test-Path -LiteralPath $localBootstrapper -PathType Leaf) { $WebView2Bootstrapper = $localBootstrapper }
}
if (-not [string]::IsNullOrWhiteSpace($WebView2Bootstrapper)) {
    $bootstrapperSignature = Get-AuthenticodeSignature -LiteralPath $WebView2Bootstrapper
    if ($bootstrapperSignature.Status -ne "Valid" -or $bootstrapperSignature.SignerCertificate.Subject -notmatch 'O=Microsoft Corporation(?:,|$)') {
        throw "The WebView2 bootstrapper must have a valid Microsoft Authenticode signature"
    }
}

Push-Location $repositoryRoot
try {
    $sourceFiles = @(git ls-files --cached --others --exclude-standard | Sort-Object -Unique | Where-Object {
        $_ -notmatch '^(dist|\.scratch|\.tooling)/' -and $_ -match '\.(go|mod|sum|svelte|ts|json|js|mjs|css|html|ps1|nsi|ico|png|woff2?)$' -and (Test-Path -LiteralPath (Join-Path $repositoryRoot $_) -PathType Leaf)
    })
    if ($LASTEXITCODE -ne 0 -or $sourceFiles.Count -eq 0) { throw "Cannot identify release source files" }
    $sourceManifest = @($sourceFiles | ForEach-Object { (Get-FileHash -LiteralPath (Join-Path $repositoryRoot $_) -Algorithm SHA256).Hash + "  " + $_ }) -join "`n"
    $sha256 = [Security.Cryptography.SHA256]::Create()
    try { $sourceDigest = ([BitConverter]::ToString($sha256.ComputeHash([Text.Encoding]::UTF8.GetBytes($sourceManifest)))).Replace('-', '').ToLowerInvariant() }
    finally { $sha256.Dispose() }
    [IO.File]::WriteAllText((Join-Path $buildOutputDirectory "source-manifest.txt"), $sourceManifest, [Text.UTF8Encoding]::new($false))
    $sourceRevision = git rev-parse --verify --quiet HEAD
    if (-not $sourceRevision) { $sourceRevision = "working-tree" }
} finally { Pop-Location }

$iconFile = Join-Path $PSScriptRoot "infrahealth.ico"
$sysoFile = Join-Path $repositoryRoot "cmd\infrahealth\rsrc_windows_amd64.syso"
if (Test-Path -LiteralPath $iconFile -PathType Leaf) {
    Write-Host "Compiling Windows executable icon from $iconFile"
    Invoke-Checked $GoBinary @("run", "github.com/akavel/rsrc@v0.10.2", "-ico", $iconFile, "-arch", "amd64", "-o", $sysoFile)
}

function Build-DesktopVariant([string] $UiMode, [string] $Tags, [string] $OutputName) {
    Write-Host "Building $OutputName ($UiMode UI)"
    $env:VITE_UI_MODE = $UiMode
    try {
        Invoke-Checked "npm" @("run", "build", "--prefix", $frontendRoot)
        Invoke-Checked "powershell" @("-NoProfile", "-ExecutionPolicy", "Bypass", "-File", $prepareScript, "-UiMode", $UiMode, "-SkipFrontendBuild")
        . $productionValidator
        $frontendIssues = @(Get-ProductionArtifactIssues -ArtifactPath (Join-Path $frontendRoot "dist") -ExpectedMode $UiMode)
        if ($frontendIssues.Count -gt 0) {
            throw ($frontendIssues -join [Environment]::NewLine)
        }
        $outputPath = Join-Path $buildOutputDirectory $OutputName
        Invoke-Checked $GoBinary @("build", "-trimpath", "-tags", $Tags, "-ldflags=-H windowsgui -X main.buildVersion=$Version -X main.sourceDigest=$sourceDigest", "-o", $outputPath, (Join-Path $repositoryRoot "cmd\infrahealth"))
        $binaryIssues = @(Get-ProductionArtifactIssues -ArtifactPath $outputPath -ExpectedMode $UiMode)
        if ($binaryIssues.Count -gt 0) {
            throw ($binaryIssues -join [Environment]::NewLine)
        }
    } finally {
        Remove-Item Env:VITE_UI_MODE -ErrorAction SilentlyContinue
    }
}

Build-DesktopVariant "production" "wails production" "infrahealth.exe"

$candidateName = "release"
$candidateDirectory = Join-Path $buildOutputDirectory $candidateName
if (Test-Path -LiteralPath $candidateDirectory) {
    throw "Release candidate already exists; refusing to overwrite: $candidateDirectory"
}
New-Item -ItemType Directory -Path $candidateDirectory -ErrorAction Stop | Out-Null
Copy-Item -LiteralPath (Join-Path $buildOutputDirectory "infrahealth.exe") -Destination $candidateDirectory
Copy-Item -LiteralPath $iconFile -Destination (Join-Path $candidateDirectory "infrahealth.ico")
@{ version = $Version; goVersion = $actualGoVersion; sourceRevision = $sourceRevision; sourceSHA256 = $sourceDigest; uiMode = "production" } |
    ConvertTo-Json | Set-Content -LiteralPath (Join-Path $candidateDirectory "release.json") -Encoding UTF8
if (-not [string]::IsNullOrWhiteSpace($WebView2Bootstrapper)) {
    $resolvedBootstrapper = (Resolve-Path -LiteralPath $WebView2Bootstrapper -ErrorAction Stop).Path
    Copy-Item -LiteralPath $resolvedBootstrapper -Destination (Join-Path $candidateDirectory "WebView2Bootstrapper.exe")
    Invoke-Checked "powershell" @("-NoProfile", "-ExecutionPolicy", "Bypass", "-File", (Join-Path $PSScriptRoot "validate-release.ps1"), "-ArtifactDirectory", $candidateDirectory)
    Write-Host "Validated production release candidate: $candidateDirectory"
} else {
    Write-Warning "Candidate is incomplete: supply the official WebView2 Evergreen bootstrapper with -WebView2Bootstrapper, then run validate-release.ps1 before building the installer."
}

New-Item -ItemType Directory -Path $distDirectory -Force | Out-Null
$publishedRelease = Join-Path $distDirectory "release"
if (Test-Path -LiteralPath $publishedRelease) {
    $oldReleasePath = [IO.Path]::GetFullPath($publishedRelease)
    $oldReleaseArchive = [IO.Path]::GetFullPath((Join-Path $buildOutputDirectory "previous-release"))
    if (-not $oldReleasePath.StartsWith($distDirectory + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase) -or -not $oldReleaseArchive.StartsWith($buildOutputDirectory + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) { throw "Invalid release archive path" }
    Move-Item -LiteralPath $oldReleasePath -Destination $oldReleaseArchive
}
Copy-Item -LiteralPath $candidateDirectory -Destination $publishedRelease -Recurse
Copy-Item -LiteralPath (Join-Path $buildOutputDirectory "infrahealth.exe") -Destination $distDirectory -Force
Write-Host "Published current binaries and production payload under $distDirectory (version $Version)"

Get-Item (Join-Path $buildOutputDirectory "infrahealth.exe") |
    Select-Object Name, Length, LastWriteTime
Write-Host "Clean production artifact directory: $candidateDirectory"
