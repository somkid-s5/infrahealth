[CmdletBinding()]
param(
  [Parameter(Mandatory = $true)]
  [string] $ArtifactDirectory,

  [switch] $RequireSignature
)

. (Join-Path $PSScriptRoot "ArtifactValidation.ps1")

$resolvedArtifactDirectory = [System.IO.Path]::GetFullPath($ArtifactDirectory)
if (-not (Test-Path -LiteralPath $resolvedArtifactDirectory -PathType Container)) {
  throw "Release artifact directory does not exist: $resolvedArtifactDirectory"
}

$errors = [System.Collections.Generic.List[string]]::new()
$requiredFiles = @("infrahealth.exe", "infrahealth.ico", "WebView2Bootstrapper.exe")
$textArtifactExtensions = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::OrdinalIgnoreCase)
foreach ($extension in @(
    ".bat", ".cfg", ".cmd", ".config", ".conf", ".csv", ".css", ".env",
    ".go", ".htm", ".html", ".ini", ".js", ".json", ".log", ".map", ".md",
    ".mjs", ".nsi", ".pem", ".ps1", ".psd1", ".psm1", ".properties", ".props", ".sh",
    ".sql", ".toml", ".ts", ".tsx", ".txt", ".xml", ".yaml", ".yml"
)) {
  [void] $textArtifactExtensions.Add($extension.Trim())
}
$credentialFileExtensions = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::OrdinalIgnoreCase)
foreach ($extension in @(".key", ".p12", ".pfx", ".p7b", ".p7c", ".jks", ".keystore")) {
  [void] $credentialFileExtensions.Add($extension)
}
$credentialPattern = $script:CredentialPattern
foreach ($requiredFile in $requiredFiles) {
  $requiredPath = Join-Path $resolvedArtifactDirectory $requiredFile
  if (-not (Test-Path -LiteralPath $requiredPath -PathType Leaf)) {
    $errors.Add("Missing required release input: $requiredFile")
  }
}

$forbiddenNames = @("node_modules", ".tooling", "go.mod", "package.json", "vite.config", "mockPreview", "mock-preview")
$allowedArtifactPath = '^(infrahealth\.exe|infrahealth\.ico|WebView2Bootstrapper\.exe|release\.json|README\.txt|SHA256SUMS\.txt|InfraHealth-[A-Za-z0-9._-]+-x64-setup\.exe)$'
foreach ($path in Get-ChildItem -LiteralPath $resolvedArtifactDirectory -Recurse -Force -File -ErrorAction SilentlyContinue) {
  $relativePath = $path.FullName.Substring($resolvedArtifactDirectory.TrimEnd([System.IO.Path]::DirectorySeparatorChar).Length).TrimStart([System.IO.Path]::DirectorySeparatorChar, [System.IO.Path]::AltDirectorySeparatorChar)
  $pathSegments = $relativePath -split '[\\/]'
  if ($relativePath -notmatch $allowedArtifactPath) { $errors.Add("Unexpected file in release artifact: $relativePath") }
  if ($credentialFileExtensions.Contains($path.Extension)) { $errors.Add("Credential or certificate material is forbidden in release artifact: $relativePath") }
  foreach ($forbiddenName in $forbiddenNames) {
    if ($pathSegments | Where-Object { $_ -like "*$forbiddenName*" }) { $errors.Add("Development dependency leaked into artifact: $relativePath") }
  }
  if ($textArtifactExtensions.Contains($path.Extension)) {
    $text = $null
    try {
      $bytes = [System.IO.File]::ReadAllBytes($path.FullName)
      if ($bytes.Length -eq 0) {
        $text = ""
      } elseif ($bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF) {
        $text = [System.Text.UTF8Encoding]::new($true, $true).GetString($bytes)
      } elseif ($bytes.Length -ge 2 -and $bytes[0] -eq 0xFF -and $bytes[1] -eq 0xFE) {
        $text = [System.Text.UnicodeEncoding]::new($false, $true, $true).GetString($bytes)
      } elseif ($bytes.Length -ge 2 -and $bytes[0] -eq 0xFE -and $bytes[1] -eq 0xFF) {
        $text = [System.Text.UnicodeEncoding]::new($true, $true, $true).GetString($bytes)
      } else {
        $text = [System.Text.UTF8Encoding]::new($false, $true).GetString($bytes)
      }
    } catch [System.Text.DecoderFallbackException] {
      $text = $null
    } catch [System.IO.IOException] {
      $errors.Add("Could not read release artifact: $($path.FullName)")
    }
    if ($null -ne $text -and $text -match $credentialPattern) {
      $errors.Add("Credential-shaped text found in artifact: $($path.FullName)")
    }
  }
}

$productionExecutable = Join-Path $resolvedArtifactDirectory "infrahealth.exe"
if (Test-Path -LiteralPath $productionExecutable -PathType Leaf) {
  foreach ($issue in @(Get-ProductionArtifactIssues -ArtifactPath $productionExecutable -ExpectedMode production)) {
    $errors.Add($issue)
  }
}

if ($errors.Count -gt 0) {
  $errors | ForEach-Object { Write-Error $_ }
  exit 1
}

if ($RequireSignature) {
  $signedCandidates = @(Get-ReleaseExecutableFiles -ArtifactDirectory $resolvedArtifactDirectory)
  if ($signedCandidates.Count -eq 0) {
    Write-Error "No executable artifacts were found to verify"
    exit 1
  }
  foreach ($candidate in $signedCandidates) {
    $signature = Get-AuthenticodeSignature -LiteralPath $candidate.FullName
    if ($signature.Status -ne "Valid") {
      Write-Error "Authenticode signature is not valid for $($candidate.Name): $($signature.Status)"
      exit 1
    }
  }
}

Write-Output "Release artifact validation passed: $resolvedArtifactDirectory"
if ($RequireSignature) {
  Write-Output "Authenticode signatures verified for executable artifacts."
} else {
  Write-Output "Signing and Windows clean-machine execution remain release-pipeline checks."
}
