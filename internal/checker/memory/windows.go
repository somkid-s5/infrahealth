package memory

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/processutil"
)

type WindowsAction string

const (
	WindowsActionCollect WindowsAction = "collect"
	WindowsActionTest    WindowsAction = "test"
)

// WindowsMemoryScript is intentionally fixed. Host, user, password, action,
// and protocol arrive through the process environment; no value is
// interpolated into PowerShell source or the command line.
const WindowsMemoryScript = `
$ErrorActionPreference = 'Stop'
$server = $env:MEMCHECK_HOST
$user = $env:MEMCHECK_USER
$pass = $env:MEMCHECK_PASS
$protocol = $env:MEMCHECK_PROTOCOL
$action = $env:MEMCHECK_ACTION
$collectInventory = $env:MEMCHECK_INVENTORY -eq '1'
$operationTimeoutSeconds = 0
if (-not [int]::TryParse($env:MEMCHECK_TIMEOUT_SECONDS, [ref]$operationTimeoutSeconds) -or $operationTimeoutSeconds -le 0) { throw 'A positive Windows operation timeout is required' }
if ([string]::IsNullOrWhiteSpace($protocol)) { throw 'A Windows transport protocol is required' }
if ($protocol -notin @('dcom', 'wsman')) { throw 'The Windows transport protocol is not allowlisted' }
$secure = [System.Security.SecureString]::new()
foreach ($character in $pass.ToCharArray()) { $secure.AppendChar($character) }
$secure.MakeReadOnly()
$credential = [pscredential]::new($user, $secure)
$session = $null
try {
    if ($protocol -eq 'dcom') {
        $options = New-CimSessionOption -Protocol Dcom
        $session = New-CimSession -ComputerName $server -Credential $credential -SessionOption $options -OperationTimeoutSec $operationTimeoutSeconds -ErrorAction Stop
    } else {
        $options = New-CimSessionOption -Protocol Wsman
        $session = New-CimSession -ComputerName $server -Credential $credential -SessionOption $options -OperationTimeoutSec $operationTimeoutSeconds -ErrorAction Stop
    }
    $os = Get-CimInstance Win32_OperatingSystem -CimSession $session -ErrorAction Stop
    if ($action -eq 'test') {
        [ordered]@{ hostname = [string]$os.CSName; capability = 'Win32_OperatingSystem' } | ConvertTo-Json -Compress
        return
    }
    if ($action -ne 'collect') { throw 'The Windows memory action is not allowlisted' }
    $availableBytes = [double]$os.FreePhysicalMemory * 1KB
    $freeBytes = $availableBytes
    try {
        $performance = Get-CimInstance Win32_PerfFormattedData_PerfOS_Memory -CimSession $session -ErrorAction Stop
        if ($null -ne $performance.AvailableBytes) { $availableBytes = [double]$performance.AvailableBytes }
        if ($null -ne $performance.FreeAndZeroPageListBytes) { $freeBytes = [double]$performance.FreeAndZeroPageListBytes }
    } catch {}
    $result = [ordered]@{
        total = [double]$os.TotalVisibleMemorySize
        free = [double]$os.FreePhysicalMemory
        available_bytes = $availableBytes
        free_bytes = $freeBytes
        hostname = [string]$os.CSName
        os_caption = [string]$os.Caption
        os_version = [string]$os.Version
        os_build = [string]$os.BuildNumber
        architecture = [string]$os.OSArchitecture
        last_boot = [string]$os.LastBootUpTime
    }
    if ($collectInventory) {
        try {
            $computer = Get-CimInstance Win32_ComputerSystem -CimSession $session -ErrorAction Stop
            $result.manufacturer = [string]$computer.Manufacturer
            $result.model = [string]$computer.Model
        } catch {}
        try {
            $bios = Get-CimInstance Win32_BIOS -CimSession $session -ErrorAction Stop
            $result.serial_number = ([string]$bios.SerialNumber).Trim()
            $result.bios_version = [string]$bios.SMBIOSBIOSVersion
        } catch {}
    }
    $result | ConvertTo-Json -Depth 6 -Compress
} finally {
    if ($session) { Remove-CimSession $session -ErrorAction SilentlyContinue }
}
`

func SelectWindowsProtocol(host string, configured WindowsProtocol) (WindowsProtocol, error) {
	configured = WindowsProtocol(strings.ToLower(strings.TrimSpace(string(configured))))
	if configured == "" {
		configured = WindowsProtocolAuto
	}
	if !configured.Valid() {
		return "", fmt.Errorf("windows protocol %q is not allowlisted", configured)
	}
	if configured != WindowsProtocolAuto {
		return configured, nil
	}
	if hostIsIP(host) {
		return WindowsProtocolDCOM, nil
	}
	return WindowsProtocolWSMan, nil
}

func BuildWindowsCommand(target Target, credential Credential, action WindowsAction) (CommandSpec, error) {
	if strings.ToLower(strings.TrimSpace(target.OS)) != "windows" {
		return CommandSpec{}, errors.New("Windows CIM command requires a windows Target")
	}
	if strings.TrimSpace(target.Host) == "" || strings.ContainsAny(target.Host, "\r\n\t ") {
		return CommandSpec{}, errors.New("Windows host is invalid")
	}
	if action != WindowsActionCollect && action != WindowsActionTest {
		return CommandSpec{}, errors.New("Windows action is not allowlisted")
	}
	protocol, err := SelectWindowsProtocol(target.Host, target.WindowsProtocol)
	if err != nil {
		return CommandSpec{}, err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(stringToUTF16LE(WindowsMemoryScript)))
	environment := map[string]string{"MEMCHECK_HOST": target.Host, "MEMCHECK_USER": credential.Username, "MEMCHECK_PASS": credential.SecretValue(), "MEMCHECK_PROTOCOL": string(protocol), "MEMCHECK_ACTION": string(action), "MEMCHECK_INVENTORY": "0", "MEMCHECK_TIMEOUT_SECONDS": windowsTimeoutSeconds(target.EffectiveTimeout())}
	if modulePath := windowsPowerShellModulePath(); modulePath != "" {
		// This collector invokes Windows PowerShell 5.1. The parent app may run
		// inside PowerShell 7 and expose incompatible modules earlier in
		// PSModulePath, so pin module discovery to Windows PowerShell locations.
		environment["PSModulePath"] = modulePath
	}
	return CommandSpec{
		Executable:     "powershell.exe",
		Args:           []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encoded},
		Env:            environment,
		Script:         WindowsMemoryScript,
		MaxOutputBytes: DefaultMaxOutputBytes,
	}, nil
}

func windowsTimeoutSeconds(timeout time.Duration) string {
	// CIM accepts whole seconds; round up and keep the process context as the
	// strict overall deadline. Zero would disable the native timeout.
	seconds := math.Ceil(timeout.Seconds())
	seconds = math.Max(1, math.Min(seconds, math.MaxInt32))
	return strconv.FormatInt(int64(seconds), 10)
}

func applyWindowsDeadline(command *CommandSpec, ctx context.Context) {
	if deadline, ok := ctx.Deadline(); ok {
		command.Env["MEMCHECK_TIMEOUT_SECONDS"] = windowsTimeoutSeconds(time.Until(deadline))
	}
}

func windowsPowerShellModulePath() string {
	paths := make([]string, 0, 2)
	if windowsDirectory := strings.TrimSpace(os.Getenv("WINDIR")); windowsDirectory != "" {
		paths = append(paths, filepath.Join(windowsDirectory, "System32", "WindowsPowerShell", "v1.0", "Modules"))
	}
	if programFiles := strings.TrimSpace(os.Getenv("ProgramFiles")); programFiles != "" {
		paths = append(paths, filepath.Join(programFiles, "WindowsPowerShell", "Modules"))
	}
	return strings.Join(paths, string(os.PathListSeparator))
}

func stringToUTF16LE(value string) []byte {
	encoded := make([]byte, 0, len(value)*2)
	for _, runeValue := range value {
		if runeValue > 0xffff {
			runeValue = utf16Replacement
		}
		encoded = append(encoded, byte(runeValue), byte(runeValue>>8))
	}
	return encoded
}

const utf16Replacement = rune(0xfffd)

// OSCommandRunner is the production process adapter. It is local to this
// checker so the shared worker can wrap it without exposing a shell interface.
type OSCommandRunner struct{}

func (OSCommandRunner) Run(ctx context.Context, spec CommandSpec) (ProcessResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(spec.Executable) == "" || strings.ContainsAny(spec.Executable, "\r\n\t ") {
		return ProcessResult{}, errors.New("PowerShell executable is invalid")
	}
	limit := spec.MaxOutputBytes
	if limit <= 0 {
		limit = DefaultMaxOutputBytes
	}
	if limit > 4*1024*1024 {
		limit = 4 * 1024 * 1024
	}
	stdout := newBoundedBuffer(limit)
	stderr := newBoundedBuffer(limit)
	command := exec.CommandContext(ctx, spec.Executable, spec.Args...)
	processutil.HideConsole(command)
	command.Stdout = stdout
	command.Stderr = stderr
	command.Env = mergedEnvironment(spec.Env)
	err := command.Run()
	result := ProcessResult{Stdout: stdout.String(), Stderr: stderr.String(), Truncated: stdout.truncated || stderr.truncated}
	if command.ProcessState != nil {
		result.ExitCode = command.ProcessState.ExitCode()
	}
	if result.Truncated {
		return result, ErrOutputLimit
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return result, contextErr
	}
	return result, err
}

func mergedEnvironment(values map[string]string) []string {
	result := os.Environ()
	if len(values) == 0 {
		return result
	}
	indices := make(map[string]int, len(result))
	for index, entry := range result {
		name, _, ok := strings.Cut(entry, "=")
		if ok {
			indices[strings.ToUpper(name)] = index
		}
	}
	for name, value := range values {
		if strings.ContainsAny(name, "=\r\n") {
			continue
		}
		entry := name + "=" + value
		if index, ok := indices[strings.ToUpper(name)]; ok {
			result[index] = entry
		} else {
			indices[strings.ToUpper(name)] = len(result)
			result = append(result, entry)
		}
	}
	return result
}

type WindowsCollector struct {
	Runner             CommandRunner
	PowerShell         string
	MaxOutputBytes     int
	MaxRetries         int
	Clock              func() time.Time
	TransientRetryWait time.Duration
}

func NewWindowsCollector(runner CommandRunner) WindowsCollector {
	return WindowsCollector{Runner: runner, MaxOutputBytes: DefaultMaxOutputBytes, Clock: time.Now, TransientRetryWait: 50 * time.Millisecond}
}

func (c WindowsCollector) now() time.Time {
	if c.Clock == nil {
		return time.Now()
	}
	return c.Clock()
}

func (c WindowsCollector) runner() CommandRunner {
	if c.Runner == nil {
		return OSCommandRunner{}
	}
	return c.Runner
}

func (c WindowsCollector) limit() int {
	if c.MaxOutputBytes <= 0 {
		return DefaultMaxOutputBytes
	}
	if c.MaxOutputBytes > 4*1024*1024 {
		return 4 * 1024 * 1024
	}
	return c.MaxOutputBytes
}

func (c WindowsCollector) Run(ctx context.Context, request RunRequest) Result {
	started := c.now().UTC()
	if ctx == nil {
		ctx = context.Background()
	}
	if validation := request.Target.Validate(); len(validation) > 0 {
		return invalidTargetResult(request.Target, validationMessage(validation))
	}
	operation, cancel := context.WithTimeout(ctx, request.EffectiveTimeout())
	defer cancel()
	command, err := BuildWindowsCommand(request.Target, request.Credential, WindowsActionCollect)
	if err != nil {
		return invalidTargetResult(request.Target, safeError(err, request.Credential.SecretValue()))
	}
	if strings.TrimSpace(c.PowerShell) != "" {
		command.Executable = c.PowerShell
	}
	command.MaxOutputBytes = c.limit()

	var lastErr error
	for attempt := 0; attempt <= maxInt(c.MaxRetries, 0); attempt++ {
		if contextErr := operation.Err(); contextErr != nil {
			result := unknownResultWithContext(operation, request.Target, contextErr, ErrorCodeCollection, request.Credential.SecretValue())
			result.RunID, result.StartedAt = request.RunID, started
			return finishWithClock(result, started, c.now)
		}
		applyWindowsDeadline(&command, operation)
		process, runErr := c.runner().Run(operation, command)
		if runErr == nil && process.ExitCode == 0 {
			parsed, parseErr := ParseWindowsMemoryOutput(process.Stdout, request.Target)
			if parseErr == nil {
				parsed.RunID = request.RunID
				parsed.StartedAt = started
				parsed.CompletedAt = c.now().UTC()
				parsed.DurationMS = nonNegativeMillis(parsed.CompletedAt.Sub(started))
				parsed.CollectionMethod = "PowerShell CIM read-only (" + command.Env["MEMCHECK_PROTOCOL"] + ")"
				return sanitizeResultWithSecrets(parsed, request.Credential.SecretValue())
			}
			lastErr = parseErr
		} else {
			lastErr = processFailure(process, runErr, request.Credential.SecretValue())
		}
		code := errorCodeFor(lastErr, operation, ErrorCodeCollection)
		if code == ErrorCodeCancelled || code == ErrorCodeTimeout || code == ErrorCodeOutputLimit {
			result := unknownResultWithContext(operation, request.Target, lastErr, code, request.Credential.SecretValue())
			result.RunID, result.StartedAt = request.RunID, started
			return finishWithClock(result, started, c.now)
		}
		if attempt < maxInt(c.MaxRetries, 0) && isTransientWindowsError(safeError(lastErr, request.Credential.SecretValue())) {
			if !waitForRetry(operation, c.TransientRetryWait, attempt) {
				break
			}
			continue
		}
		break
	}
	result := unknownResultWithContext(operation, request.Target, lastErr, ErrorCodeCollection, request.Credential.SecretValue())
	result.RunID, result.StartedAt = request.RunID, started
	return finishWithClock(result, started, c.now)
}

func (c WindowsCollector) TestConnection(ctx context.Context, request RunRequest) ConnectionResult {
	started := c.now().UTC()
	if ctx == nil {
		ctx = context.Background()
	}
	if validation := request.Target.Validate(); len(validation) > 0 {
		return connectionUnknown("Target configuration is invalid", ErrorCodeInvalidConfiguration, started, map[string]any{"validation": validationMessage(validation)})
	}
	operation, cancel := context.WithTimeout(ctx, request.EffectiveTimeout())
	defer cancel()
	command, err := BuildWindowsCommand(request.Target, request.Credential, WindowsActionTest)
	if err != nil {
		return connectionUnknown("Windows capability check could not start", ErrorCodeInvalidConfiguration, started, map[string]any{"error": safeError(err, request.Credential.SecretValue())})
	}
	if strings.TrimSpace(c.PowerShell) != "" {
		command.Executable = c.PowerShell
	}
	command.MaxOutputBytes = c.limit()
	applyWindowsDeadline(&command, operation)
	process, runErr := c.runner().Run(operation, command)
	if runErr != nil || process.ExitCode != 0 {
		failure := processFailure(process, runErr, request.Credential.SecretValue())
		code := errorCodeFor(failure, operation, ErrorCodeCollection)
		return connectionUnknown(safeError(failure, request.Credential.SecretValue()), code, started, map[string]any{"protocol": command.Env["MEMCHECK_PROTOCOL"]})
	}
	return connectionOK("Windows CIM capability and authentication check succeeded", "PowerShell CIM read-only", started, map[string]any{"protocol": command.Env["MEMCHECK_PROTOCOL"]})
}

func processFailure(process ProcessResult, runErr error, secrets ...string) error {
	message := processMessage(process)
	if message != "native command returned no evidence" {
		message = RedactText(message, secrets...)
		if runErr != nil {
			return fmt.Errorf("%w: %s", runErr, message)
		}
		return errors.New(message)
	}
	if runErr != nil {
		return runErr
	}
	return errors.New(message)
}

func firstError(primary, fallback error) error {
	if primary != nil {
		return primary
	}
	return fallback
}

func waitForRetry(ctx context.Context, wait time.Duration, attempt int) bool {
	if wait <= 0 {
		return true
	}
	timer := time.NewTimer(wait * time.Duration(attempt+1))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func maxInt(value, minimum int) int {
	if value < minimum {
		return minimum
	}
	return value
}

func nonNegativeMillis(value time.Duration) int64 {
	if value < 0 {
		return 0
	}
	return value.Milliseconds()
}

func finishWithClock(result Result, started time.Time, now func() time.Time) Result {
	if result.CompletedAt.IsZero() {
		result.CompletedAt = now().UTC()
	}
	result.StartedAt = started.UTC()
	result.DurationMS = nonNegativeMillis(result.CompletedAt.Sub(started))
	return sanitizeResult(result)
}

func isTransientWindowsError(value string) bool {
	value = strings.ToLower(value)
	for _, marker := range []string{
		"timed out", "timeout", "rpc server is unavailable", "server is not operational",
		"network path was not found", "connection reset", "transport error",
	} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}

type windowsPayload struct {
	Values map[string]json.RawMessage
}

func ParseWindowsMemoryOutput(output string, target Target) (Result, error) {
	output, truncated := BoundedOutput(output, DefaultMaxOutputBytes)
	if truncated {
		return Result{}, ErrOutputLimit
	}
	start := strings.IndexByte(output, '{')
	end := strings.LastIndexByte(output, '}')
	if start < 0 || end < start {
		return Result{}, errors.New("Windows CIM output did not contain a JSON object")
	}
	var values map[string]json.RawMessage
	decoder := json.NewDecoder(strings.NewReader(output[start : end+1]))
	if err := decoder.Decode(&values); err != nil {
		return Result{}, fmt.Errorf("parse Windows CIM JSON: %w", err)
	}
	total, hasTotalBytes, err := rawNumber(values, "total_bytes")
	if err != nil {
		return Result{}, err
	}
	if !hasTotalBytes {
		totalKB, ok, numberErr := rawNumber(values, "total")
		if numberErr != nil || !ok {
			return Result{}, errors.New("Windows CIM output did not contain total memory")
		}
		total = totalKB * 1024
	}
	freeKB, _, err := rawNumber(values, "free")
	if err != nil {
		return Result{}, err
	}
	available, hasAvailable, err := rawNumber(values, "available_bytes")
	if err != nil {
		return Result{}, err
	}
	free, hasFree, err := rawNumber(values, "free_bytes")
	if err != nil {
		return Result{}, err
	}
	if !hasAvailable || available <= 0 {
		available = freeKB * 1024
	}
	if !hasFree || free <= 0 {
		free = freeKB * 1024
	}
	totalInt, err := positiveInt64(total)
	if err != nil {
		return Result{}, err
	}
	availableInt, err := nonNegativeInt64(available)
	if err != nil {
		return Result{}, err
	}
	freeInt, err := nonNegativeInt64(free)
	if err != nil {
		return Result{}, err
	}
	if availableInt > totalInt {
		availableInt = totalInt
	}
	used := totalInt - availableInt
	measurements, err := measurementsFromBytes(totalInt, used, availableInt, freeInt)
	if err != nil {
		return Result{}, err
	}
	evidence := map[string]any{
		"hostname":     rawString(values, "hostname"),
		"os_name":      rawString(values, "os_caption"),
		"os_version":   rawString(values, "os_version"),
		"os_build":     rawString(values, "os_build"),
		"architecture": rawString(values, "architecture"),
		"last_boot":    rawString(values, "last_boot"),
	}
	for _, key := range []string{"manufacturer", "model", "serial_number", "bios_version"} {
		if value := rawString(values, key); value != "" {
			evidence[key] = value
		}
	}
	request := RunRequest{Target: target}
	result := resultFromMemory(request, time.Now().UTC(), measurements, evidence, "PowerShell CIM read-only")
	return sanitizeResult(result), nil
}

func rawNumber(values map[string]json.RawMessage, key string) (float64, bool, error) {
	raw, ok := values[key]
	if !ok || string(raw) == "null" {
		return 0, false, nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return 0, true, fmt.Errorf("Windows CIM field %q is not numeric", key)
	}
	value, err := strconv.ParseFloat(string(number), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, true, fmt.Errorf("Windows CIM field %q is not finite", key)
	}
	return value, true, nil
}

func rawString(values map[string]json.RawMessage, key string) string {
	var value string
	if err := json.Unmarshal(values[key], &value); err != nil {
		return ""
	}
	return ensureBounded(value, 512)
}

func positiveInt64(value float64) (int64, error) {
	if value <= 0 || value > float64(math.MaxInt64) || math.Trunc(value) != value {
		return 0, errors.New("host returned invalid total memory")
	}
	return int64(value), nil
}

func nonNegativeInt64(value float64) (int64, error) {
	if value < 0 || value > float64(math.MaxInt64) || math.Trunc(value) != value {
		return 0, errors.New("host returned invalid memory measurement")
	}
	return int64(value), nil
}
