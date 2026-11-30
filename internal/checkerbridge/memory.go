package checkerbridge

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/checker/memory"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
)

func memoryCredential(material credential.Material) memory.Credential {
	secret := material.Password
	if secret == "" {
		secret = material.Token
	}
	if secret == "" {
		secret = material.PrivateKey
	}
	return memory.Credential{Username: material.Username, Password: material.Password, PrivateKey: material.PrivateKey, Secret: secret}
}

type memoryChecker struct {
	checker     *memory.Checker
	credentials credential.Provider
}

func newMemoryChecker(provider credential.Provider) *memoryChecker {
	fingerprints := memory.NewMemoryFingerprintStore()
	confirmer := memory.FingerprintConfirmFunc(func(ctx context.Context, target memory.Target, presented string) (bool, error) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		return memory.FingerprintsMatch(target.SSHFingerprint, presented), nil
	})
	linux := memory.NewLinuxCollector(newNativeMemorySSHDialer(), fingerprints, confirmer)
	return &memoryChecker{checker: memory.NewChecker(memory.NewWindowsCollector(nil), linux), credentials: provider}
}

func (c *memoryChecker) Metadata() domain.CheckerMetadata {
	return domain.CheckerMetadata{Key: domain.CheckerMemory, DisplayName: "Server Memory", Version: memory.CheckerVersion}
}

func (c *memoryChecker) Validate(target domain.Target) []domain.ValidationError {
	local := memoryTarget(target)
	validation := make([]domain.ValidationError, 0)
	for _, item := range c.checker.Validate(local) {
		validation = append(validation, domain.ValidationError{Field: item.Field, Code: "invalid", Message: item.Message})
	}
	return validation
}

func (c *memoryChecker) TestConnection(ctx context.Context, target domain.Target) domain.ConnectionResult {
	material, diagnostic := resolveCredential(ctx, c.credentials, target.CredentialProfileID)
	if diagnostic.present() {
		return unknownConnection("Server Memory", diagnostic)
	}
	return c.testConnectionWithCredentials(ctx, target, material)
}

func (c *memoryChecker) TestConnectionWithCredentials(ctx context.Context, target domain.Target, material credential.Material) domain.ConnectionResult {
	if diagnostic := requireCredential(target.CredentialProfileID, material); diagnostic.present() {
		return unknownConnection("Server Memory", diagnostic)
	}
	return c.testConnectionWithCredentials(ctx, target, material)
}

func (c *memoryChecker) testConnectionWithCredentials(ctx context.Context, target domain.Target, material credential.Material) domain.ConnectionResult {
	result := c.checker.TestConnection(ctx, memory.RunRequest{Target: memoryTarget(target), Credential: memoryCredential(material)})
	return domain.ConnectionResult{Status: domain.HealthStatus(result.Status), Summary: result.Summary, CollectionMethod: result.CollectionMethod, CapabilityCode: string(result.ErrorCode), CheckedAt: time.Now().UTC()}
}

func (c *memoryChecker) Run(ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) domain.Result {
	reference := credentialReference(request)
	material, diagnostic := resolveCredential(ctx, c.credentials, reference)
	if diagnostic.present() {
		return unknownResult(request, memory.CheckerVersion, "Server Memory", diagnostic)
	}
	localTarget := memoryTarget(request.Target)
	if request.CredentialRef != "" {
		localTarget.CredentialRef = request.CredentialRef
	}
	localRequest := memory.RunRequest{RunID: request.RunID, Target: localTarget, Credential: memoryCredential(material), Timeout: time.Duration(request.TimeoutMS) * time.Millisecond}
	result := c.checker.Run(ctx, localRequest)
	return memoryResult(request, result, sink)
}

func memoryTarget(target domain.Target) memory.Target {
	configuration := target.Configuration
	os := strings.ToLower(strings.TrimSpace(configuration["os"]))
	if os == "" {
		os = strings.ToLower(strings.TrimSpace(configuration["platform"]))
	}
	if os == "" {
		os = "windows"
	}
	port, _ := strconv.Atoi(configuration["port"])
	timeoutSeconds, _ := strconv.Atoi(configuration["timeoutSeconds"])
	protocol := memory.WindowsProtocol(configuration["windowsProtocol"])
	if protocol == "" {
		protocol = memory.WindowsProtocolAuto
	}
	return memory.Target{ID: target.ID, Name: target.Name, Host: target.Endpoint, OS: os, Port: port, SSHFingerprint: strings.TrimSpace(target.Transport.SSHFingerprint), CredentialRef: target.CredentialProfileID, TimeoutSeconds: timeoutSeconds, WindowsProtocol: protocol}
}

func memoryResult(request domain.RunRequest, result memory.Result, sink func(domain.ProgressEvent)) domain.Result {
	if sink != nil {
		sink(domain.ProgressEvent{ProtocolVersion: domain.WorkerProtocol, RunID: request.RunID, TargetID: request.Target.ID, CheckerKey: domain.CheckerMemory, Phase: "completed", Message: result.Summary, Percent: 100, At: result.CompletedAt})
	}
	converted := domain.Result{
		SchemaVersion:    domain.ResultSchemaVersion,
		CheckerVersion:   result.CheckerVersion,
		RunID:            request.RunID,
		TargetID:         request.Target.ID,
		CheckerKey:       domain.CheckerMemory,
		Status:           domain.HealthStatus(result.Status),
		StartedAt:        result.StartedAt,
		CompletedAt:      result.CompletedAt,
		DurationMillis:   result.DurationMS,
		Summary:          result.Summary,
		CollectionMethod: result.CollectionMethod,
		Partial:          result.Partial,
	}
	measurements := result.Measurements
	if measurements.TotalBytes > 0 {
		converted.Measurements = []domain.Measurement{
			{Name: "total_bytes", Value: measurements.TotalBytes, Unit: "bytes"},
			{Name: "used_bytes", Value: measurements.UsedBytes, Unit: "bytes"},
			{Name: "available_bytes", Value: measurements.AvailableBytes, Unit: "bytes"},
			{Name: "free_bytes", Value: measurements.FreeBytes, Unit: "bytes"},
			{Name: "used_percent", Value: measurements.UsedPercent, Unit: "percent"},
			{Name: "available_percent", Value: measurements.AvailablePercent, Unit: "percent"},
			{Name: "free_percent", Value: measurements.FreePercent, Unit: "percent"},
		}
	}
	for _, finding := range result.Findings {
		converted.Findings = append(converted.Findings, domain.Finding{Code: finding.Code, Title: finding.Code, Detail: finding.Message, Severity: domain.HealthStatus(finding.Status)})
	}
	for key, value := range result.Evidence {
		converted.Evidence = append(converted.Evidence, domain.Evidence{Label: key, Value: safeValue(value)})
	}
	return converted.Safe()
}
