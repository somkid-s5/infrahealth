package memory

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestClassifyAvailableMemoryUsesLegacyBoundaries(t *testing.T) {
	tests := []struct {
		name string
		pct  float64
		want Status
	}{
		{name: "critical below ten", pct: 9.99, want: StatusCritical},
		{name: "ten is warning", pct: 10, want: StatusWarning},
		{name: "warning below twenty five", pct: 24.99, want: StatusWarning},
		{name: "twenty five is ok", pct: 25, want: StatusOK},
		{name: "zero is critical", pct: 0, want: StatusCritical},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClassifyAvailablePercent(tt.pct, DefaultThresholds); got != tt.want {
				t.Fatalf("ClassifyAvailablePercent(%v) = %q, want %q", tt.pct, got, tt.want)
			}
		})
	}
}

func TestAggregateStatusUsesUnknownBeforeOK(t *testing.T) {
	got := AggregateStatus([]Result{
		{Status: StatusOK},
		{Status: StatusUnknown},
	})
	if got != StatusUnknown {
		t.Fatalf("AggregateStatus() = %q, want UNKNOWN", got)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestTargetValidationRejectsUnsafeConfiguration(t *testing.T) {
	target := Target{
		OS:              "windows",
		Host:            "  ",
		WindowsProtocol: WindowsProtocol("ssh"),
		Timeout:         -time.Second,
	}
	errs := target.Validate()
	if len(errs) < 3 {
		t.Fatalf("Validate() returned %d errors, want host, protocol, and timeout errors: %#v", len(errs), errs)
	}
}

func TestRedactionCoversStructuredEvidenceAndErrors(t *testing.T) {
	secret := "very-secret-value"
	value := map[string]any{
		"password": secret,
		"nested":   []any{"Authorization: Bearer abc123", "safe"},
		"message":  "request failed password=" + secret,
	}
	clean := RedactValue(value, secret)
	serialized := string(mustJSON(t, clean))
	if strings.Contains(serialized, secret) {
		t.Fatalf("redacted value still contains secret: %s", serialized)
	}
	if !strings.Contains(serialized, "***") {
		t.Fatalf("redacted value did not contain a mask: %s", serialized)
	}
}

func TestCheckerCancellationProducesUnknownWithoutLeakingSecret(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	checker := NewChecker(WindowsCollector{}, LinuxCollector{})
	result := checker.Run(ctx, RunRequest{
		Target:     Target{ID: "linux-1", Name: "linux-1", Host: "192.0.2.20", OS: "linux"},
		Credential: Credential{Username: "operator", Password: "password-marker"},
	})

	if result.Status != StatusUnknown || result.ErrorCode != ErrorCodeCancelled {
		t.Fatalf("cancelled result = %#v, want UNKNOWN/CANCELLED", result)
	}
	if strings.Contains(string(mustJSON(t, result)), "password-marker") {
		t.Fatal("cancelled result leaked credential")
	}
}

type fakeCommandRunner struct {
	results []ProcessResult
	errors  []error
	calls   []CommandSpec
}

func (f *fakeCommandRunner) Run(_ context.Context, spec CommandSpec) (ProcessResult, error) {
	f.calls = append(f.calls, spec)
	index := len(f.calls) - 1
	var result ProcessResult
	if index < len(f.results) {
		result = f.results[index]
	}
	if index < len(f.errors) && f.errors[index] != nil {
		return result, f.errors[index]
	}
	return result, nil
}

func TestProcessMessageUnwrapsPowerShellCLIXML(t *testing.T) {
	message := processMessage(ProcessResult{Stderr: "#< CLIXML\n<Objs><S S=\"Error\">Access denied_x000D__x000A_while opening CIM session</S></Objs>"})
	if strings.Contains(message, "<Objs>") || !strings.Contains(message, "Access denied while opening CIM session") {
		t.Fatalf("PowerShell CLIXML error was not normalized: %q", message)
	}
}

func TestWindowsCollectorRetriesOnlyTransientFailure(t *testing.T) {
	runner := &fakeCommandRunner{
		results: []ProcessResult{
			{ExitCode: 1, Stderr: "RPC server is unavailable."},
			{ExitCode: 0, Stdout: `{"total":1048576,"free":1048576,"available_bytes":805306368,"free_bytes":524288000,"hostname":"WIN-01"}`},
		},
	}
	collector := NewWindowsCollector(runner)
	collector.MaxRetries = 1
	result := collector.Run(context.Background(), RunRequest{
		Target:     Target{ID: "win-1", Name: "WIN-01", Host: "192.0.2.10", OS: "windows", WindowsProtocol: WindowsProtocolDCOM},
		Credential: Credential{Username: "operator", Password: "secret"},
	})

	if result.Status != StatusOK {
		t.Fatalf("retry result = %#v, want OK", result)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("runner calls = %d, want 2", len(runner.calls))
	}
	if runner.calls[0].Env["MEMCHECK_PASS"] != "secret" {
		t.Fatal("collector did not pass credential through the process environment adapter")
	}
	if strings.Contains(strings.Join(runner.calls[0].Args, " "), "secret") {
		t.Fatal("credential leaked into PowerShell arguments")
	}
}

func TestWindowsCollectorKeepsSanitizedPowerShellFailure(t *testing.T) {
	newFailureRunner := func() *fakeCommandRunner {
		return &fakeCommandRunner{
			results: []ProcessResult{{ExitCode: 1, Stderr: "Access denied for password=secret"}},
			errors:  []error{errors.New("exit status 1")},
		}
	}
	request := RunRequest{
		Target:     Target{ID: "win-1", Name: "WIN-01", Host: "192.0.2.10", OS: "windows", WindowsProtocol: WindowsProtocolDCOM},
		Credential: Credential{Username: "operator", Password: "secret"},
	}

	result := NewWindowsCollector(newFailureRunner()).Run(context.Background(), request)
	if result.Status != StatusUnknown || len(result.Findings) == 0 || !strings.Contains(result.Findings[0].Message, "Access denied") {
		t.Fatalf("failed collection lost its useful error: %#v", result)
	}
	if strings.Contains(string(mustJSON(t, result)), "secret") || strings.Contains(string(mustJSON(t, result)), "password=secret") {
		t.Fatalf("failed collection exposed a credential: %#v", result)
	}

	connection := NewWindowsCollector(newFailureRunner()).TestConnection(context.Background(), request)
	if connection.Status != StatusUnknown || !strings.Contains(connection.Summary, "Access denied") {
		t.Fatalf("failed connection test lost its useful error: %#v", connection)
	}
	if strings.Contains(connection.Summary, "secret") || strings.Contains(connection.Summary, "password=secret") {
		t.Fatalf("failed connection test exposed a credential: %#v", connection)
	}
}

func TestWindowsCollectorTimeoutIsUnknown(t *testing.T) {
	runner := &fakeCommandRunner{errors: []error{context.DeadlineExceeded}}
	collector := NewWindowsCollector(runner)
	result := collector.Run(context.Background(), RunRequest{
		Target:     Target{ID: "win-1", Name: "WIN-01", Host: "192.0.2.10", OS: "windows"},
		Credential: Credential{Username: "operator", Password: "secret"},
		Timeout:    time.Millisecond,
	})
	if result.Status != StatusUnknown || result.ErrorCode != ErrorCodeTimeout {
		t.Fatalf("timeout result = %#v, want UNKNOWN/TIMEOUT", result)
	}
}

func TestUnknownErrorNormalization(t *testing.T) {
	result := unknownResult(Target{ID: "x", Name: "x", Host: "192.0.2.1"}, errors.New("password=secret"), ErrorCodeCollection)
	if result.Status != StatusUnknown || strings.Contains(string(mustJSON(t, result)), "secret") {
		t.Fatalf("unknown result was not normalized/redacted: %#v", result)
	}
}
