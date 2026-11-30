package runner

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/checkerbridge"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
)

// RunDeterministic is a production-safe built-in checker used to exercise the
// full lifecycle before infrastructure-specific checkers are linked. It has
// no network access and is never seeded with demo Targets.
func RunDeterministic(ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) domain.Result {
	started := time.Now().UTC()
	status := domain.StatusOK
	if raw := strings.ToUpper(request.Target.Configuration["deterministic_status"]); raw != "" {
		status = domain.NormalizeStatus(domain.HealthStatus(raw))
	}
	if delayRaw := request.Target.Configuration["deterministic_delay_ms"]; delayRaw != "" {
		if delay, err := strconv.Atoi(delayRaw); err == nil && delay > 0 {
			timer := time.NewTimer(time.Duration(delay) * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return domain.UnknownResult(request.RunID, request.Target, "Cancelled by operator", started)
			case <-timer.C:
			}
		}
	}
	if request.Target.Configuration["deterministic_behavior"] == "crash" {
		panic("deterministic worker crash")
	}
	emit := func(phase, message string, percent int) {
		if sink != nil {
			sink(domain.ProgressEvent{ProtocolVersion: ProtocolVersion, RunID: request.RunID, TargetID: request.Target.ID, CheckerKey: request.Target.CheckerKey, Phase: phase, Message: message, Percent: percent, At: time.Now().UTC()})
		}
	}
	emit("starting", "Starting deterministic Health Checker", 10)
	select {
	case <-ctx.Done():
		return domain.UnknownResult(request.RunID, request.Target, "Cancelled by operator", started)
	default:
	}
	emit("collecting", "Collecting deterministic evidence", 60)
	result := domain.Result{
		SchemaVersion:    domain.ResultSchemaVersion,
		CheckerVersion:   "1.0.0",
		RunID:            request.RunID,
		TargetID:         request.Target.ID,
		CheckerKey:       request.Target.CheckerKey,
		Status:           status,
		StartedAt:        started,
		CompletedAt:      time.Now().UTC(),
		Summary:          fmt.Sprintf("Deterministic check for %s completed", request.Target.Name),
		Measurements:     []domain.Measurement{{Name: "deterministic", Value: true}},
		CollectionMethod: "built-in deterministic checker",
	}
	if status != domain.StatusOK {
		result.Findings = []domain.Finding{{Code: "deterministic.status", Title: "Configured deterministic status", Detail: "The deterministic checker was configured to exercise a non-OK lifecycle", Severity: status}}
	}
	emit("completed", "Deterministic check completed", 100)
	return result.Safe()
}

func WorkerMain(ctx context.Context, input io.Reader, output io.Writer) (err error) {
	return workerMainWithProvider(ctx, input, output, credential.NewDefaultProvider())
}

func workerMainWithProvider(ctx context.Context, input io.Reader, output io.Writer, provider credential.Provider) (err error) {
	message, err := ReadFrame(input)
	if err != nil {
		return err
	}
	if message.Type != MessageRequest || message.Request == nil {
		return ErrUnexpectedMessage
	}
	request := *message.Request
	defer func() {
		if recovered := recover(); recovered != nil {
			_ = WriteFrame(output, Message{ProtocolVersion: ProtocolVersion, Type: MessageDiagnostic, RequestID: message.RequestID, Error: "worker crashed", At: time.Now().UTC()})
			err = fmt.Errorf("worker panic: %v", recovered)
		}
	}()
	sink := func(event domain.ProgressEvent) {
		_ = WriteFrame(output, Message{ProtocolVersion: ProtocolVersion, Type: MessageProgress, RequestID: message.RequestID, Progress: &event, At: event.At})
	}
	if request.ProtocolVersion != ProtocolVersion {
		return WriteFrame(output, Message{ProtocolVersion: ProtocolVersion, Type: MessageDiagnostic, RequestID: message.RequestID, Error: "worker protocol version is incompatible", At: time.Now().UTC()})
	}
	if domain.RetiredWebLogic(request.Run.Target) {
		return WriteFrame(output, Message{ProtocolVersion: ProtocolVersion, Type: MessageDiagnostic, RequestID: message.RequestID, Error: "This Health Checker is unavailable", At: time.Now().UTC()})
	}
	credentialRef := strings.TrimSpace(request.Run.CredentialRef)
	if credentialRef != "" {
		if provider == nil {
			return writeCredentialUnavailable(output, message.RequestID, request.Run)
		}
		material, resolveErr := provider.Get(ctx, credentialRef)
		if resolveErr != nil {
			return writeCredentialUnavailable(output, message.RequestID, request.Run)
		}
		// Keep the resolved material inside this worker process. The bridge
		// receives a provider, never a domain/IPC credential field.
		provider = resolvedCredentialProvider{Provider: provider, Reference: credentialRef, Material: material}
	}
	if request.Run.Target.CheckerKey == domain.CheckerDeterministic {
		result := RunDeterministic(ctx, request.Run, sink)
		return WriteFrame(output, Message{ProtocolVersion: ProtocolVersion, Type: MessageResult, RequestID: message.RequestID, Result: &result, At: result.CompletedAt})
	}
	checker, ok := checkerbridge.FeatureCheckers(provider)[request.Run.Target.CheckerKey]
	if !ok {
		return WriteFrame(output, Message{ProtocolVersion: ProtocolVersion, Type: MessageDiagnostic, RequestID: message.RequestID, Error: "Health Checker is not available in this worker", At: time.Now().UTC()})
	}
	result := checker.Run(ctx, request.Run, sink)
	return WriteFrame(output, Message{ProtocolVersion: ProtocolVersion, Type: MessageResult, RequestID: message.RequestID, Result: &result, At: result.CompletedAt})
}

func writeCredentialUnavailable(output io.Writer, requestID string, request domain.RunRequest) error {
	now := time.Now().UTC()
	result := domain.UnknownResult(request.RunID, request.Target, "Credential Profile material is unavailable", now)
	result.Findings = []domain.Finding{{Code: "credential_unavailable", Title: "Credential Profile unavailable", Detail: "The worker could not resolve the saved Credential Profile material", Severity: domain.StatusUnknown}}
	return WriteFrame(output, Message{ProtocolVersion: ProtocolVersion, Type: MessageResult, RequestID: requestID, Result: &result, At: now})
}

type resolvedCredentialProvider struct {
	Provider  credential.Provider
	Reference string
	Material  credential.Material
}

func (p resolvedCredentialProvider) Put(ctx context.Context, reference string, material credential.Material) error {
	return p.Provider.Put(ctx, reference, material)
}

func (p resolvedCredentialProvider) Get(ctx context.Context, reference string) (credential.Material, error) {
	if strings.TrimSpace(reference) == strings.TrimSpace(p.Reference) {
		return p.Material, nil
	}
	return p.Provider.Get(ctx, reference)
}

func (p resolvedCredentialProvider) Delete(ctx context.Context, reference string) error {
	return p.Provider.Delete(ctx, reference)
}
