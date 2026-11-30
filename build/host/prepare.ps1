param(
    [switch]$SkipFrontendBuild,
    [ValidateSet("production", "mock")]
    [string]$UiMode = "production"
)

$ErrorActionPreference = "Stop"
$repositoryRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot "..\.."))
$frontendRoot = Join-Path $repositoryRoot "frontend"
$frontendDist = Join-Path $frontendRoot "dist"
$embeddedDist = Join-Path $PSScriptRoot "frontend\dist"

if (-not $SkipFrontendBuild) {
    $previousUiMode = $env:VITE_UI_MODE
    $env:VITE_UI_MODE = $UiMode
    try {
        & npm run build --prefix $frontendRoot
        if ($LASTEXITCODE -ne 0) {
            throw "frontend build failed with exit code $LASTEXITCODE"
        }
    }
    finally {
        if ($null -eq $previousUiMode) {
            Remove-Item Env:VITE_UI_MODE -ErrorAction SilentlyContinue
        }
        else {
            $env:VITE_UI_MODE = $previousUiMode
        }
    }
}

$index = Join-Path $frontendDist "index.html"
if (-not (Test-Path -LiteralPath $index -PathType Leaf)) {
    throw "frontend/dist/index.html is missing; build the frontend before staging Wails assets"
}
$modeStamp = Join-Path $frontendDist "ui-mode.txt"
if (-not (Test-Path -LiteralPath $modeStamp -PathType Leaf)) {
    throw "frontend/dist/ui-mode.txt is missing; rebuild the frontend with the requested UI mode"
}
$builtUiMode = (Get-Content -LiteralPath $modeStamp -Raw).Trim()
if ($builtUiMode -ne $UiMode) {
    throw "frontend/dist was built for '$builtUiMode', but '$UiMode' assets were requested; rebuild the frontend before staging"
}

New-Item -ItemType Directory -Force -Path $embeddedDist | Out-Null
Get-ChildItem -LiteralPath $embeddedDist -Force |
    Where-Object { $_.Name -ne ".keep" } |
    ForEach-Object { Remove-Item -LiteralPath $_.FullName -Recurse -Force }
Copy-Item -Path (Join-Path $frontendDist "*") -Destination $embeddedDist -Recurse -Force
Write-Host "Staged frontend assets in $embeddedDist"
