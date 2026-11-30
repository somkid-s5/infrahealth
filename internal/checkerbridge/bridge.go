// Package checkerbridge adapts checker-local contracts to the application and
// worker result envelope. It deliberately keeps credentials as input-only
// values and reports an explicit capability diagnostic when a concrete vendor
// transport has not been configured.
package checkerbridge

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/security"
)

func FeatureCheckers(providers ...credential.Provider) map[domain.CheckerKey]domain.Checker {
	var provider credential.Provider
	if len(providers) > 0 {
		provider = providers[0]
	}
	return map[domain.CheckerKey]domain.Checker{
		domain.CheckerMemory:          newMemoryChecker(provider),
		domain.CheckerActiveDirectory: newActiveDirectoryChecker(provider),
		domain.CheckerOracle:          newOracleChecker(provider),
		domain.CheckerHardware:        newHardwareChecker(provider),
		domain.CheckerServiceChecks:   newServiceChecksChecker(provider),
	}
}

type capabilityDiagnostic struct {
	code    string
	message string
}

func (d capabilityDiagnostic) present() bool { return d.code != "" }

func capabilityValidation(d capabilityDiagnostic) domain.ValidationError {
	return domain.ValidationError{Field: "configuration", Code: d.code, Message: d.message}
}

func unknownConnection(name string, d capabilityDiagnostic) domain.ConnectionResult {
	return domain.ConnectionResult{
		Status:           domain.StatusUnknown,
		Summary:          fmt.Sprintf("%s: %s", name, d.message),
		CapabilityCode:   d.code,
		CollectionMethod: "capability diagnostics",
		CheckedAt:        time.Now().UTC(),
	}
}

func unknownResult(request domain.RunRequest, version string, name string, d capabilityDiagnostic) domain.Result {
	now := time.Now().UTC()
	return security.DefaultRedactor().SafeResult(domain.Result{
		SchemaVersion:    domain.ResultSchemaVersion,
		CheckerVersion:   version,
		RunID:            request.RunID,
		TargetID:         request.Target.ID,
		CheckerKey:       request.Target.CheckerKey,
		Status:           domain.StatusUnknown,
		StartedAt:        now,
		CompletedAt:      now,
		Summary:          fmt.Sprintf("%s: %s", name, d.message),
		CollectionMethod: "capability diagnostics",
		Partial:          true,
		Findings:         []domain.Finding{{Code: d.code, Title: name + " capability unavailable", Detail: d.message, Severity: domain.StatusUnknown}},
	})
}

func credentialReference(request domain.RunRequest) string {
	if strings.TrimSpace(request.CredentialRef) != "" {
		return strings.TrimSpace(request.CredentialRef)
	}
	return strings.TrimSpace(request.Target.CredentialProfileID)
}

func resolveCredential(ctx context.Context, provider credential.Provider, reference string) (credential.Material, capabilityDiagnostic) {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return credential.Material{}, capabilityDiagnostic{}
	}
	if provider == nil {
		// Keep the zero-argument FeatureCheckers helper useful for local
		// transport tests. Production entry points always inject a provider;
		// the worker additionally fails closed before reaching this path.
		return credential.Material{}, capabilityDiagnostic{}
	}
	material, err := provider.Get(ctx, reference)
	if err != nil {
		return credential.Material{}, capabilityDiagnostic{code: "credential_unavailable", message: "Credential Profile material is unavailable"}
	}
	return material, capabilityDiagnostic{}
}

func requireCredential(reference string, material credential.Material) capabilityDiagnostic {
	if strings.TrimSpace(reference) != "" && material.Empty() {
		return capabilityDiagnostic{code: "credential_unavailable", message: "Credential Profile material is unavailable"}
	}
	return capabilityDiagnostic{}
}
