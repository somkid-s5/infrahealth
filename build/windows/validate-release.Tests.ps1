$scriptPath = Join-Path $PSScriptRoot "validate-release.ps1"
$artifactValidationPath = Join-Path $PSScriptRoot "ArtifactValidation.ps1"
$powershellPath = (Get-Command pwsh -ErrorAction SilentlyContinue).Source
if ([string]::IsNullOrWhiteSpace($powershellPath)) {
  $powershellPath = (Get-Command powershell -ErrorAction Stop).Source
}

Describe "validate-release.ps1" {
  BeforeEach {
    $artifactDirectory = Join-Path ([System.IO.Path]::GetTempPath()) ("infrahealth-release-test-" + [guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Path $artifactDirectory | Out-Null
    foreach ($requiredFile in @("infrahealth.exe", "infrahealth.ico", "WebView2Bootstrapper.exe")) {
      [System.IO.File]::WriteAllBytes((Join-Path $artifactDirectory $requiredFile), [byte[]](0x00, 0x01, 0x02, 0x03))
    }
  }

  AfterEach {
    Remove-Item -LiteralPath $artifactDirectory -Recurse -Force -ErrorAction SilentlyContinue
  }

  It "detects credential-shaped printable strings embedded in the production executable" {
    [System.IO.File]::WriteAllBytes(
      (Join-Path $artifactDirectory "infrahealth.exe"),
      [System.Text.Encoding]::ASCII.GetBytes("MZ password: 'binary-secret-marker-long'")
    )

    $output = & $powershellPath -NoProfile -File $scriptPath -ArtifactDirectory $artifactDirectory 2>&1 | Out-String

    $LASTEXITCODE | Should Be 1
    $output | Should Match "Credential-shaped text found in production artifact"
  }

  It "rejects mock fixtures embedded in the production executable" {
    [System.IO.File]::WriteAllBytes(
      (Join-Path $artifactDirectory "infrahealth.exe"),
      [System.Text.Encoding]::ASCII.GetBytes("MZ mock-memory-01")
    )

    $output = & $powershellPath -NoProfile -File $scriptPath -ArtifactDirectory $artifactDirectory 2>&1 | Out-String

    $LASTEXITCODE | Should Be 1
    $output | Should Match "Mock fixture marker found in production artifact"
  }

  It "scans valid UTF-8 text artifacts for credential-shaped text" {
    Set-Content -LiteralPath (Join-Path $artifactDirectory "release.txt") -Value "Bearer release-secret-marker" -Encoding utf8

    $output = & $powershellPath -NoProfile -File $scriptPath -ArtifactDirectory $artifactDirectory 2>&1 | Out-String

    $LASTEXITCODE | Should Be 1
    $output | Should Match "Credential-shaped text"
  }

  It "preserves required artifact checks" {
    Remove-Item -LiteralPath (Join-Path $artifactDirectory "infrahealth.ico")

    $output = & $powershellPath -NoProfile -File $scriptPath -ArtifactDirectory $artifactDirectory 2>&1 | Out-String

    $LASTEXITCODE | Should Be 1
    $output | Should Match "Missing required release input: infrahealth.ico"
  }

  It "accepts a clean release directory with only required artifacts" {
    $output = & $powershellPath -NoProfile -File $scriptPath -ArtifactDirectory $artifactDirectory 2>&1 | Out-String

    $LASTEXITCODE | Should Be 0
    $output | Should Match "Release artifact validation passed"
  }

  It "rejects development dependencies included in a release artifact" {
    $dependencyDirectory = Join-Path $artifactDirectory "node_modules\example"
    New-Item -ItemType Directory -Path $dependencyDirectory -Force | Out-Null
    Set-Content -LiteralPath (Join-Path $dependencyDirectory "package.json") -Value '{"name":"example"}' -Encoding utf8

    $output = & $powershellPath -NoProfile -File $scriptPath -ArtifactDirectory $artifactDirectory 2>&1 | Out-String

    $LASTEXITCODE | Should Be 1
    $output | Should Match "Development dependency leaked into artifact"
  }

  It "accepts only the named release metadata alongside the required payload" {
    Set-Content -LiteralPath (Join-Path $artifactDirectory "release.json") -Value '{"version":"2026.10.11","uiMode":"production"}' -Encoding utf8
    Set-Content -LiteralPath (Join-Path $artifactDirectory "README-TEAM.md") -Value 'Internal team installation instructions' -Encoding utf8
    Set-Content -LiteralPath (Join-Path $artifactDirectory "SHA256SUMS.txt") -Value 'sanitized-checksum  infrahealth.exe' -Encoding utf8
    $output = & $powershellPath -NoProfile -File $scriptPath -ArtifactDirectory $artifactDirectory 2>&1 | Out-String
    $LASTEXITCODE | Should Be 0
    Set-Content -LiteralPath (Join-Path $artifactDirectory "old-build-notes.txt") -Value 'obsolete output' -Encoding utf8
    $output = & $powershellPath -NoProfile -File $scriptPath -ArtifactDirectory $artifactDirectory 2>&1 | Out-String
    $LASTEXITCODE | Should Be 1
    $output | Should Match "Unexpected"
  }

  It "rejects private-key and certificate files even when their contents are binary" {
    [System.IO.File]::WriteAllBytes((Join-Path $artifactDirectory "release.key"), [byte[]](0x00, 0x01, 0x02))

    $output = & $powershellPath -NoProfile -File $scriptPath -ArtifactDirectory $artifactDirectory 2>&1 | Out-String

    $LASTEXITCODE | Should Be 1
    $output | Should Match "Credential or certificate material is forbidden"
  }

  It "finds nested executables for the recursive signature gate" {
    . $artifactValidationPath
    $nestedDirectory = Join-Path $artifactDirectory "nested"
    New-Item -ItemType Directory -Path $nestedDirectory | Out-Null
    $nestedExecutable = Join-Path $nestedDirectory "unsigned.exe"
    [System.IO.File]::WriteAllBytes($nestedExecutable, [byte[]](0x00, 0x01, 0x02))

    $executables = @(Get-ReleaseExecutableFiles -ArtifactDirectory $artifactDirectory)

    @($executables | Where-Object FullName -eq $nestedExecutable).Count | Should Be 1
  }

  It "requires fixture data in a mock build and rejects it in a production bundle" {
    . $artifactValidationPath
    $bundleDirectory = Join-Path $artifactDirectory "bundle"
    New-Item -ItemType Directory -Path $bundleDirectory | Out-Null
    $bundleFile = Join-Path $bundleDirectory "app.js"
    Set-Content -LiteralPath $bundleFile -Value "mock-memory-01" -Encoding utf8

    @(Get-ProductionArtifactIssues -ArtifactPath $bundleDirectory -ExpectedMode "production") | Should Not BeNullOrEmpty
    @(Get-ProductionArtifactIssues -ArtifactPath $bundleDirectory -ExpectedMode "mock") | Should BeNullOrEmpty
  }

  It "does not mistake credential form fields wired to variables for stored secrets" {
    . $artifactValidationPath
    $bundleDirectory = Join-Path $artifactDirectory "bundle"
    New-Item -ItemType Directory -Path $bundleDirectory | Out-Null
    Set-Content -LiteralPath (Join-Path $bundleDirectory "app.js") -Value 'const form={password:e,token:t,privateKey:r}' -Encoding utf8

    @(Get-ProductionArtifactIssues -ArtifactPath $bundleDirectory -ExpectedMode "production") | Should BeNullOrEmpty
  }

  It "recognizes Basic credentials only after decoding printable user and password text" {
    . $artifactValidationPath
    $credential = [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes("release-user:release-password-marker"))

    (Test-BinaryCredentialMaterial -Content "MZ Basic $credential") | Should Be $true
    (Test-BinaryCredentialMaterial -Content "x509: invalid basic constraints: malformed tbs certificate") | Should Be $false
  }

  It "recognizes a JWT in executable strings after decoding its header and payload" {
    . $artifactValidationPath
    $header = [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes('{"alg":"HS256","typ":"JWT"}')).TrimEnd('=').Replace('+', '-').Replace('/', '_')
    $payload = [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes('{"sub":"operator"}')).TrimEnd('=').Replace('+', '-').Replace('/', '_')

    (Test-BinaryCredentialMaterial -Content "Bearer $header.$payload.signature-marker-long") | Should Be $true
  }

  It "recognizes opaque bearer credentials in executable strings" {
    . $artifactValidationPath

    (Test-BinaryCredentialMaterial -Content "MZ Bearer opaque-secret-token-string") | Should Be $true
  }

  It "recognizes predictable bearer values through the production artifact gate" {
    . $artifactValidationPath
    $executable = Join-Path $artifactDirectory "infrahealth.exe"
    [System.IO.File]::WriteAllBytes($executable, [System.Text.Encoding]::ASCII.GetBytes("MZ Bearer password-password-2026"))

    @(Get-ProductionArtifactIssues -ArtifactPath $executable -ExpectedMode "production") | Should Not BeNullOrEmpty
    (Test-BinaryCredentialMaterial -Content "MZ Bearer abc123xyz789012") | Should Be $true
  }

  It "ignores short bearer fragments but rejects other short dot-leading values" {
    . $artifactValidationPath

    (Test-BinaryCredentialMaterial -Content "MZ Bearer short") | Should Be $false
    (Test-BinaryCredentialMaterial -Content "MZ Bearer .abcdefghijkln") | Should Be $true
  }

  It "exempts only the verified hardware Go string-pool boundary" {
    . $artifactValidationPath
    (Test-BinaryCredentialMaterial -Content "MZ Bearer .status.unusedpercent") | Should Be $false
    (Test-BinaryCredentialMaterial -Content "MZ Bearer .status.unusedpercenX") | Should Be $true
  }
}
