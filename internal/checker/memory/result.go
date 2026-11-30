package memory

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

func newResult(request RunRequest, started time.Time) Result {
	return Result{
		SchemaVersion:    ResultSchemaVersion,
		Checker:          CheckerKey,
		CheckerVersion:   CheckerVersion,
		RunID:            request.RunID,
		TargetID:         request.Target.ID,
		TargetName:       request.Target.Name,
		Host:             request.Target.Host,
		OS:               strings.ToLower(strings.TrimSpace(request.Target.OS)),
		Status:           StatusUnknown,
		StartedAt:        started.UTC(),
		CollectionMethod: "server-memory",
	}
}

func finishResult(result Result, started time.Time) Result {
	completed := time.Now().UTC()
	if result.CompletedAt.IsZero() {
		result.CompletedAt = completed
	}
	if result.StartedAt.IsZero() {
		result.StartedAt = started.UTC()
	}
	if result.DurationMS == 0 && !result.CompletedAt.Before(result.StartedAt) {
		result.DurationMS = result.CompletedAt.Sub(result.StartedAt).Milliseconds()
	}
	result = sanitizeResult(result)
	return result
}

func unknownResult(target Target, err error, code ErrorCode) Result {
	now := time.Now().UTC()
	if code == "" {
		code = ErrorCodeCollection
		if contextCode := classifyContextError(nil, err); contextCode != "" {
			code = contextCode
		}
	}
	result := Result{
		SchemaVersion:    ResultSchemaVersion,
		Checker:          CheckerKey,
		CheckerVersion:   CheckerVersion,
		TargetID:         target.ID,
		TargetName:       target.Name,
		Host:             target.Host,
		OS:               strings.ToLower(target.OS),
		Status:           StatusUnknown,
		Summary:          unknownSummary(code),
		StartedAt:        now,
		CompletedAt:      now,
		CollectionMethod: "server-memory",
		Partial:          true,
		ErrorCode:        code,
	}
	if err != nil {
		message := safeError(err)
		if message != "" && message != result.Summary {
			result.Findings = []Finding{{Code: string(code), Status: StatusUnknown, Message: message}}
		}
	}
	return sanitizeResult(result)
}

func unknownResultWithContext(ctx context.Context, target Target, err error, fallback ErrorCode, secret string) Result {
	code := classifyContextError(ctx, err)
	if code == "" {
		code = fallback
	}
	result := unknownResult(target, err, code)
	if secret != "" {
		result = sanitizeResultWithSecrets(result, secret)
	}
	return result
}

func measurementsFromBytes(total, used, available, free int64) (MemoryMeasurements, error) {
	if total <= 0 || used < 0 || available < 0 || free < 0 {
		return MemoryMeasurements{}, errors.New("host returned invalid memory values")
	}
	if available > total {
		available = total
	}
	if free > total {
		free = total
	}
	if used > total {
		used = total
	}
	measurements := MemoryMeasurements{
		TotalBytes:       total,
		UsedBytes:        used,
		AvailableBytes:   available,
		FreeBytes:        free,
		TotalGB:          bytesToGB(total),
		UsedGB:           bytesToGB(used),
		AvailableGB:      bytesToGB(available),
		FreeGB:           bytesToGB(free),
		UsedPercent:      percent(used, total),
		AvailablePercent: percent(available, total),
		FreePercent:      percent(free, total),
	}
	return measurements, nil
}

func bytesToGB(value int64) float64 { return float64(value) / (1024 * 1024 * 1024) }

func percent(value, total int64) float64 {
	if total <= 0 {
		return math.NaN()
	}
	return float64(value) / float64(total) * 100
}

func resultFromMemory(request RunRequest, started time.Time, measurements MemoryMeasurements, evidence map[string]any, method string) Result {
	status := Classify(measurements.AvailablePercent)
	result := newResult(request, started)
	result.Status = status
	result.Measurements = measurements
	result.HasMeasurements = true
	result.Evidence = sanitizeEvidence(evidence, request.Credential.SecretValue())
	result.CollectionMethod = method
	result.Summary = fmt.Sprintf(
		"Total %.2f GB · Used %.2f GB (%.1f%%) · Available %.2f GB (%.1f%%) · Free %.2f GB (%.1f%%)",
		measurements.TotalGB,
		measurements.UsedGB,
		measurements.UsedPercent,
		measurements.AvailableGB,
		measurements.AvailablePercent,
		measurements.FreeGB,
		measurements.FreePercent,
	)
	if status != StatusOK {
		message := "Available memory below warning threshold"
		code := "memory.available.warning"
		if status == StatusCritical {
			message = "Available memory below critical threshold"
			code = "memory.available.critical"
		}
		result.Findings = []Finding{{Code: code, Status: status, Message: message, Details: map[string]any{
			"available_percent":  measurements.AvailablePercent,
			"warning_threshold":  DefaultThresholds.WarningAvailablePercent,
			"critical_threshold": DefaultThresholds.CriticalAvailablePercent,
		}}}
	}
	return result
}

func sanitizeResult(result Result) Result {
	return sanitizeResultWithSecrets(result)
}

func sanitizeResultWithSecrets(result Result, secrets ...string) Result {
	result.SchemaVersion = ResultSchemaVersion
	result.Checker = CheckerKey
	if result.CheckerVersion == "" {
		result.CheckerVersion = CheckerVersion
	}
	result.Status = NormalizeStatus(string(result.Status))
	result.Summary = RedactText(ensureBounded(result.Summary, DefaultMaxOutputBytes, secrets...), secrets...)
	result.TargetName = RedactText(ensureBounded(result.TargetName, 512, secrets...), secrets...)
	result.Host = RedactText(ensureBounded(result.Host, 512, secrets...), secrets...)
	for index := range result.Findings {
		result.Findings[index].Status = NormalizeStatus(string(result.Findings[index].Status))
		result.Findings[index].Message = RedactText(ensureBounded(result.Findings[index].Message, DefaultMaxOutputBytes, secrets...), secrets...)
		result.Findings[index].Details = sanitizeEvidence(result.Findings[index].Details, secrets...)
	}
	result.Evidence = sanitizeEvidence(result.Evidence, secrets...)
	if result.Status == StatusOK {
		result.ErrorCode = ""
	}
	return result
}

func connectionOK(summary, method string, started time.Time, evidence map[string]any) ConnectionResult {
	return ConnectionResult{
		Status: StatusOK, OK: true, Summary: summary,
		DurationMS: time.Since(started).Milliseconds(), CollectionMethod: method,
		Evidence: sanitizeEvidence(evidence),
	}
}

func connectionUnknown(summary string, code ErrorCode, started time.Time, evidence map[string]any) ConnectionResult {
	return ConnectionResult{
		Status: StatusUnknown, OK: false, Summary: summary, ErrorCode: code,
		DurationMS: time.Since(started).Milliseconds(), Evidence: sanitizeEvidence(evidence),
	}
}

func errorCodeFor(err error, ctx context.Context, fallback ErrorCode) ErrorCode {
	if code := classifyContextError(ctx, err); code != "" {
		return code
	}
	var mismatch *FingerprintMismatchError
	if errors.As(err, &mismatch) {
		return ErrorCodeFingerprintChanged
	}
	if errors.Is(err, ErrFingerprintRequired) {
		return ErrorCodeFingerprintRequired
	}
	if errors.Is(err, ErrOutputLimit) {
		return ErrorCodeOutputLimit
	}
	return fallback
}
