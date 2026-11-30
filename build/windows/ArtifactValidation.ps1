$script:MockFixtureMarkers = @(
    "mock-memory-01",
    "mock-profile-windows",
    "mock-run-latest",
    "Mock read-only adapter"
)
$script:CredentialPattern = '(?i)(-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]{20,}?-----END [A-Z0-9 ]*PRIVATE KEY-----|(?:Bearer|Basic)\s+[A-Za-z0-9._~+/=-]{8,}|["'']?(?:--)?(?:password|passwd|pwd|token|secret|api[_-]?key|access[_-]?token|client[_-]?secret|authorization|cookie|private[_-]?key|passphrase)["'']?\s*[:=]\s*["''][^\r\n"'']{8,}["''])'
$script:BinaryCredentialPattern = '(?i)(-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]{20,}?-----END [A-Z0-9 ]*PRIVATE KEY-----|["'']?(?:--)?(?:password|passwd|pwd|token|secret|api[_-]?key|access[_-]?token|client[_-]?secret|authorization|cookie|private[_-]?key|passphrase)["'']?\s*[:=]\s*["''][^\r\n"'']{8,}["''])'
# Exact SHA-256 (base64) of verified non-credential Go string-pool boundaries.
# hardware/2 adds the adjacent literals .status + .unused + percent, whose
# source definitions are in checkerbridge/servicechecks.go, checkerbridge/hardware.go
# and domain/model.go. The Public Preview boundary is UNKNOWN + seconds
# + percent from status.go, local_system_windows.go and memory.go.
# Any different value still trips the secret scan.
$script:KnownBinaryBearerBoundaryDigests = @(
    'SuygTelewrFzjda+AtUuC7Ui7zFJATTCrQ6jRTK1qJg=',
    'IsbR7b0BIskjOqxBgUhjXXmAJ/YPbw2bt1eMCiSrDBk=',
    'xnxdGYJx+7dkb+KSAcVOJwlFkcQRYG5FWpbtK4WcMzo='
)
$script:InspectableTextExtensions = [System.Collections.Generic.HashSet[string]]::new([System.StringComparer]::OrdinalIgnoreCase)
foreach ($extension in @(".bat", ".cfg", ".cmd", ".config", ".conf", ".csv", ".css", ".env", ".go", ".htm", ".html", ".ini", ".js", ".json", ".log", ".map", ".md", ".mjs", ".nsi", ".pem", ".ps1", ".psd1", ".psm1", ".properties", ".props", ".sh", ".sql", ".toml", ".ts", ".tsx", ".txt", ".xml", ".yaml", ".yml")) {
    [void] $script:InspectableTextExtensions.Add($extension)
}

function Get-ArtifactInspectionText([string] $Path) {
    $bytes = [System.IO.File]::ReadAllBytes($Path)
    $extension = [System.IO.Path]::GetExtension($Path)
    if ($extension -ieq ".exe") {
        $ascii = [System.Text.Encoding]::ASCII.GetString($bytes)
        $unicode = [System.Text.Encoding]::Unicode.GetString($bytes) -replace "`0+", "`n"
        return "$ascii`n$unicode"
    }

    if ($bytes.Length -ge 2 -and $bytes[0] -eq 0xFF -and $bytes[1] -eq 0xFE) {
        return [System.Text.UnicodeEncoding]::new($false, $true, $true).GetString($bytes)
    }
    if ($bytes.Length -ge 2 -and $bytes[0] -eq 0xFE -and $bytes[1] -eq 0xFF) {
        return [System.Text.UnicodeEncoding]::new($true, $true, $true).GetString($bytes)
    }
    if ($bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF) {
        return [System.Text.UTF8Encoding]::new($true, $true).GetString($bytes)
    }
    return [System.Text.UTF8Encoding]::new($false, $true).GetString($bytes)
}

function Test-BinaryCredentialMaterial([string] $Content) {
    if ([regex]::IsMatch($Content, $script:BinaryCredentialPattern)) {
        return $true
    }

    # A Basic authorization value in an executable is considered secret only
    # when it decodes to the printable user:password form. This avoids treating
    # adjacent Go string constants as a credential during raw binary scanning.
    foreach ($match in [regex]::Matches($Content, '(?i)Basic\s+([A-Za-z0-9+/]{20,}={0,2})')) {
        $encoded = $match.Groups[1].Value
        if ($encoded.Length % 4 -eq 1) { continue }
        while ($encoded.Length % 4 -ne 0) { $encoded += '=' }
        try {
            $decodedBytes = [Convert]::FromBase64String($encoded)
            $decoded = [System.Text.Encoding]::UTF8.GetString($decodedBytes)
            if ($decoded.Contains(':') -and $decoded -notmatch '[^ -~]') {
                return $true
            }
        } catch {
            continue
        }
    }

    # In executables, adjacent Go string constants can resemble bearer tokens.
    # Treat a binary match as a JWT only after its header and payload decode as
    # JSON, rather than rejecting any long dot-separated printable sequence.
    foreach ($match in [regex]::Matches($Content, '(?i)Bearer\s+([A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})')) {
        $segments = $match.Groups[1].Value.Split('.')
        try {
            $header = ConvertFrom-Base64UrlUtf8 -Value $segments[0] | ConvertFrom-Json -ErrorAction Stop
            $null = ConvertFrom-Base64UrlUtf8 -Value $segments[1] | ConvertFrom-Json -ErrorAction Stop
            if (-not [string]::IsNullOrWhiteSpace([string] $header.alg)) {
                return $true
            }
        } catch {
            continue
        }
    }

    # Opaque access tokens are not necessarily JWTs and can have low entropy
    # when manually configured. Treat common alphanumeric token values as
    # material to review from 8 characters onward. The current production
    # executable has verified Go string-pool boundaries that look like
    # dot-leading tokens; exempt only those exact values by SHA-256 digest.
    # This keeps the exception narrow while short, low-entropy configured
    # bearer tokens still fail the release gate.
    foreach ($match in [regex]::Matches($Content, '(?i)Bearer\s+([A-Za-z0-9._~+/=-]{8,})')) {
        $sha256 = [System.Security.Cryptography.SHA256]::Create()
        try {
            $tokenDigest = [Convert]::ToBase64String($sha256.ComputeHash([System.Text.Encoding]::UTF8.GetBytes($match.Groups[1].Value)))
        } finally {
            $sha256.Dispose()
        }
        if ($script:KnownBinaryBearerBoundaryDigests -ccontains $tokenDigest) {
            continue
        }
        return $true
    }
    return $false
}

function ConvertFrom-Base64UrlUtf8([string] $Value) {
    $encoded = $Value.Replace('-', '+').Replace('_', '/')
    while ($encoded.Length % 4 -ne 0) { $encoded += '=' }
    return [System.Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($encoded))
}

function Get-ProductionArtifactIssues {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)]
        [string] $ArtifactPath,

        [Parameter(Mandatory = $true)]
        [ValidateSet("production", "mock")]
        [string] $ExpectedMode
    )

    $resolvedPath = [System.IO.Path]::GetFullPath($ArtifactPath)
    if (Test-Path -LiteralPath $resolvedPath -PathType Container) {
        $files = @(Get-ChildItem -LiteralPath $resolvedPath -Recurse -File -Force | Where-Object {
            $_.Extension -ieq ".exe" -or $script:InspectableTextExtensions.Contains($_.Extension)
        })
    } elseif (Test-Path -LiteralPath $resolvedPath -PathType Leaf) {
        $files = @(Get-Item -LiteralPath $resolvedPath)
    } else {
        return @("Artifact path does not exist: $resolvedPath")
    }

    $issues = [System.Collections.Generic.List[string]]::new()
    $foundMockFixture = $false
    foreach ($file in $files) {
        try {
            $content = Get-ArtifactInspectionText -Path $file.FullName
        } catch {
            $issues.Add("Could not inspect production artifact: $($file.FullName)")
            continue
        }

        foreach ($marker in $script:MockFixtureMarkers) {
            if ($content.IndexOf($marker, [System.StringComparison]::OrdinalIgnoreCase) -ge 0) {
                $foundMockFixture = $true
                if ($ExpectedMode -eq "production") {
                    $issues.Add("Mock fixture marker found in production artifact: $($file.FullName)")
                }
            }
        }
        if ($ExpectedMode -eq "production") {
            $credentialFound = if ([System.IO.Path]::GetExtension($file.FullName) -ieq ".exe") {
                Test-BinaryCredentialMaterial -Content $content
            } else {
                [regex]::IsMatch($content, $script:CredentialPattern)
            }
            if ($credentialFound) {
                $issues.Add("Credential-shaped text found in production artifact: $($file.FullName)")
            }
        }
    }

    if ($ExpectedMode -eq "mock" -and -not $foundMockFixture) {
        $issues.Add("Mock artifact does not contain a known fixture marker: $resolvedPath")
    }
    return $issues.ToArray()
}

function Get-ReleaseExecutableFiles([string] $ArtifactDirectory) {
    return @(Get-ChildItem -LiteralPath $ArtifactDirectory -Recurse -Force -File -Filter "*.exe" -ErrorAction SilentlyContinue)
}
