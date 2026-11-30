package checkerbridge

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/infrahealth/desktop/internal/checker/servicechecks"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
	"github.com/infrahealth/desktop/internal/security"
)

type serviceChecksChecker struct {
	credentials credential.Provider
}

func newServiceChecksChecker(provider credential.Provider) domain.Checker {
	return serviceChecksChecker{credentials: provider}
}

func (serviceChecksChecker) Metadata() domain.CheckerMetadata {
	return domain.CheckerMetadata{Key: domain.CheckerServiceChecks, DisplayName: "Service Checks", Version: "servicechecks-1"}
}

func (serviceChecksChecker) Validate(target domain.Target) []domain.ValidationError {
	validation := domain.ValidateTarget(target)
	config, diagnostic := serviceChecksConfig(target)
	if diagnostic.present() {
		return append(validation, capabilityValidation(diagnostic))
	}
	for _, item := range servicechecks.ValidateServiceChecksConfig(config) {
		if strings.HasPrefix(item.Field, "hosts[0].filesystems") {
			item.Field = "configuration.filesystemPaths"
		}
		validation = append(validation, domain.ValidationError{Field: item.Field, Code: item.Code, Message: item.Message})
	}
	return validation
}

func (c serviceChecksChecker) TestConnection(ctx context.Context, target domain.Target) domain.ConnectionResult {
	return c.testConnection(ctx, target, newServiceCredentialProvider(c.credentials))
}

func (c serviceChecksChecker) TestConnectionWithCredentials(ctx context.Context, target domain.Target, material credential.Material) domain.ConnectionResult {
	if diagnostic := requireCredential(target.CredentialProfileID, material); diagnostic.present() {
		return unknownConnection("Service Checks", diagnostic)
	}
	return c.testConnection(ctx, target, fixedServiceCredentialProvider{material: material})
}

func (c serviceChecksChecker) testConnection(ctx context.Context, target domain.Target, credentials servicechecks.CredentialProvider) domain.ConnectionResult {
	config, diagnostic := serviceChecksConfig(target)
	if diagnostic.present() {
		return unknownConnection("Service Checks", diagnostic)
	}
	getter, sshFactory, sftpFactory, diagnostic := newServiceChecksTransports(config, credentials)
	if diagnostic.present() {
		return unknownConnection("Service Checks", diagnostic)
	}
	if config.HTTPHealth != nil {
		return serviceChecksComponentConnection(servicechecks.RunHTTPHealth(ctx, *config.HTTPHealth, getter, nil))
	}
	if len(config.Hosts) == 1 {
		component := (servicechecks.HostChecker{SSH: sshFactory}).Run(ctx, config.Hosts[0])
		return serviceChecksComponentConnection(component)
	}
	if len(config.Inbound) == 1 {
		component := (servicechecks.InboundChecker{SFTP: sftpFactory}).Run(ctx, config.Inbound[0])
		return serviceChecksComponentConnection(component)
	}
	return unknownConnection("Service Checks", capabilityDiagnostic{code: "unsupported_component", message: "The configured Service Checks component has no supported read-only adapter"})
}

func (c serviceChecksChecker) Run(ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) domain.Result {
	config, diagnostic := serviceChecksConfig(request.Target)
	if diagnostic.present() {
		return unknownResult(request, "servicechecks-1", "Service Checks", diagnostic)
	}
	if request.CredentialRef != "" {
		overrideServiceCredentialRef(&config, request.CredentialRef)
	}
	getter, sshFactory, sftpFactory, diagnostic := newServiceChecksTransports(config, newServiceCredentialProvider(c.credentials))
	if diagnostic.present() {
		return unknownResult(request, "servicechecks-1", "Service Checks", diagnostic)
	}
	local := servicechecks.ServiceChecksChecker{HTTP: getter, SSH: sshFactory, SFTP: sftpFactory}.Run(ctx, config).Safe()
	if sink != nil {
		sink(domain.ProgressEvent{ProtocolVersion: domain.WorkerProtocol, RunID: request.RunID, TargetID: request.Target.ID, CheckerKey: domain.CheckerServiceChecks, Phase: "completed", Message: local.Summary, Percent: 100, At: local.CompletedAt})
	}
	return serviceChecksResult(request, local)
}

type serviceCredentialProvider struct {
	provider credential.Provider
}

func (p serviceCredentialProvider) Resolve(ctx context.Context, reference servicechecks.CredentialRef) (servicechecks.Credential, error) {
	if p.provider == nil {
		return servicechecks.Credential{}, errors.New("credential provider unavailable")
	}
	material, err := p.provider.Get(ctx, reference.ProfileID)
	if err != nil {
		return servicechecks.Credential{}, errors.New("credential material unavailable")
	}
	return servicechecks.Credential{Username: material.Username, Password: material.Password, Token: material.Token, PrivateKey: material.PrivateKey}, nil
}

type fixedServiceCredentialProvider struct {
	material credential.Material
}

func (p fixedServiceCredentialProvider) Resolve(_ context.Context, _ servicechecks.CredentialRef) (servicechecks.Credential, error) {
	return servicechecks.Credential{Username: p.material.Username, Password: p.material.Password, Token: p.material.Token, PrivateKey: p.material.PrivateKey}, nil
}

func newServiceCredentialProvider(provider credential.Provider) servicechecks.CredentialProvider {
	if provider == nil {
		return nil
	}
	return serviceCredentialProvider{provider: provider}
}

func overrideServiceCredentialRef(config *servicechecks.ServiceChecksConfig, reference string) {
	if config == nil {
		return
	}
	if config.HTTPHealth != nil {
		config.HTTPHealth.CredentialProfileID = reference
	}
	for index := range config.Hosts {
		config.Hosts[index].CredentialProfileID = reference
	}
	for index := range config.Inbound {
		config.Inbound[index].CredentialProfileID = reference
	}
}

func serviceChecksConfig(target domain.Target) (servicechecks.ServiceChecksConfig, capabilityDiagnostic) {
	configuration := target.Configuration
	component := strings.ToLower(strings.TrimSpace(configurationValue(configuration, "component", "componentType", "kind", "type")))
	if component == "" {
		return servicechecks.ServiceChecksConfig{}, capabilityDiagnostic{code: "unsupported_component", message: "Service Checks requires configuration.component to select a supported read-only component"}
	}
	timeout := durationFromSeconds(configuration["timeoutSeconds"])
	credentialProfileID := target.CredentialProfileID
	if credentialProfileID == "" {
		credentialProfileID = configurationValue(configuration, "credentialProfileID", "credentialProfileId", "credentialRef")
	}
	transport := serviceChecksTransportPolicy(target.Transport)
	sshFingerprint := configurationValue(configuration, "sshFingerprint", "pinnedSSHFingerprint")
	if sshFingerprint == "" {
		sshFingerprint = strings.TrimSpace(target.Transport.SSHFingerprint)
	}
	config := servicechecks.ServiceChecksConfig{ID: target.ID, Name: target.Name, Timeout: timeout}
	switch component {
	case "http-health":
		expected := 0
		if value := strings.TrimSpace(configuration["expectedStatus"]); value != "" {
			parsed, err := strconv.Atoi(value)
			expected = parsed
			if err != nil || parsed < 200 || parsed > 599 {
				return servicechecks.ServiceChecksConfig{}, capabilityDiagnostic{code: "invalid_status", message: "Expected HTTP status must be between 200 and 599"}
			}
		}
		config.HTTPHealth = &servicechecks.HTTPHealthConfig{ID: target.ID, Name: target.Name, Endpoint: target.Endpoint, ExpectedStatus: expected, CredentialProfileID: credentialProfileID, Timeout: timeout, Transport: transport}
	case "host", "host-resource", "host-capacity", "zfs":
		hostAddress := configurationValue(configuration, "address", "host")
		if hostAddress == "" {
			hostAddress = strings.TrimSpace(target.Endpoint)
		}
		thresholds := servicechecks.DefaultHostThresholds()
		if value := floatConfiguration(configuration, "cpuWarningPercent"); value > 0 {
			thresholds.CPUWarningPercent = value
		}
		if value := floatConfiguration(configuration, "cpuCriticalPercent"); value > 0 {
			thresholds.CPUCriticalPercent = value
		}
		if value := floatConfiguration(configuration, "memoryAvailableWarningPercent"); value > 0 {
			thresholds.MemoryAvailableWarningPct = value
		}
		if value := floatConfiguration(configuration, "memoryAvailableCriticalPercent"); value > 0 {
			thresholds.MemoryAvailableCriticalPct = value
		}
		if value := floatConfiguration(configuration, "filesystemWarningPercent"); value > 0 {
			thresholds.FilesystemWarningPercent = value
		}
		if value := floatConfiguration(configuration, "filesystemCriticalPercent"); value > 0 {
			thresholds.FilesystemCriticalPercent = value
		}
		config.Hosts = []servicechecks.HostTarget{{
			ID:                   target.ID,
			Name:                 target.Name,
			Address:              hostAddress,
			CredentialProfileID:  credentialProfileID,
			PinnedSSHFingerprint: sshFingerprint,
			TrustOnFirstUse:      false,
			Timeout:              timeout,
			Transport:            transport,
			Filesystems:          filesystemTargets(configuration),
			Thresholds:           thresholds,
		}}
	case "inbound", "inbound-file", "sftp", "file":
		maxAge := 0
		if value := strings.TrimSpace(configuration["maxAgeMinutes"]); value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 1 || parsed > 525600 {
				return servicechecks.ServiceChecksConfig{}, capabilityDiagnostic{code: "invalid_file_age", message: "Maximum file age must be between 1 and 525600 minutes"}
			}
			maxAge = parsed
		}
		config.Inbound = []servicechecks.InboundFileTarget{{
			ID:                   target.ID,
			Label:                target.Name,
			Host:                 strings.TrimSpace(configurationValue(configuration, "host", "sftpHost")),
			Folder:               configurationValue(configuration, "folder", "remoteFolder", "path"),
			FilenamePattern:      configurationValue(configuration, "filenamePattern"),
			MaxAgeMinutes:        maxAge,
			CredentialProfileID:  credentialProfileID,
			PinnedSSHFingerprint: sshFingerprint,
			TrustOnFirstUse:      false,
			Timeout:              timeout,
		}}
		if config.Inbound[0].Host == "" {
			config.Inbound[0].Host = strings.TrimSpace(target.Endpoint)
		}
	default:
		return servicechecks.ServiceChecksConfig{}, capabilityDiagnostic{code: "unsupported_component", message: "The configured Service Checks component is not supported by the read-only bridge"}
	}
	return config, capabilityDiagnostic{}
}

func serviceChecksTransportPolicy(policy domain.TransportPolicy) servicechecks.TransportPolicy {
	if !policy.VerifyTLS && !policy.AllowInsecureHTTP && !policy.AllowInsecureTLS && strings.TrimSpace(policy.CustomCAPEM) == "" {
		policy.VerifyTLS = true
	}
	return servicechecks.TransportPolicy{VerifyTLS: policy.VerifyTLS, AllowInsecureHTTP: policy.AllowInsecureHTTP, AllowInsecureTLS: policy.AllowInsecureTLS, CustomCAPEM: policy.CustomCAPEM}
}

func newServiceChecksHTTPGetter(config servicechecks.ServiceChecksConfig, credentials servicechecks.CredentialProvider) (servicechecks.HTTPGetter, capabilityDiagnostic) {
	if config.HTTPHealth != nil {
		client, err := servicechecks.NewReadOnlyHTTPClientWithCredentials(config.HTTPHealth.Endpoint, config.HTTPHealth.Transport, credentials)
		if err != nil {
			return nil, capabilityDiagnostic{code: "transport_unavailable", message: "Service Checks read-only HTTP transport is unavailable"}
		}
		return client, capabilityDiagnostic{}
	}
	return nil, capabilityDiagnostic{}
}

func newServiceChecksTransports(config servicechecks.ServiceChecksConfig, credentials servicechecks.CredentialProvider) (servicechecks.HTTPGetter, servicechecks.SSHFactory, servicechecks.SFTPFactory, capabilityDiagnostic) {
	getter, diagnostic := newServiceChecksHTTPGetter(config, credentials)
	if diagnostic.present() {
		return nil, nil, nil, diagnostic
	}
	var sshFactory servicechecks.SSHFactory
	if len(config.Hosts) > 0 {
		sshFactory = servicechecks.NewReadOnlySSHFactory(credentials)
	}
	var sftpFactory servicechecks.SFTPFactory
	if len(config.Inbound) > 0 {
		sftpFactory = servicechecks.NewReadOnlySFTPFactory(credentials)
	}
	return getter, sshFactory, sftpFactory, capabilityDiagnostic{}
}

func serviceChecksComponentConnection(component servicechecks.ComponentResult) domain.ConnectionResult {
	return domain.ConnectionResult{
		Status:           domain.HealthStatus(component.Status),
		Summary:          component.Summary,
		CapabilityCode:   component.ErrorCode,
		CollectionMethod: component.CollectionMethod,
		CheckedAt:        component.CompletedAt,
	}
}

func filesystemTargets(configuration map[string]string) []servicechecks.FilesystemTarget {
	paths := splitConfigurationList(configurationValue(configuration, "filesystemPaths", "filesystems", "paths"))
	result := make([]servicechecks.FilesystemTarget, 0, len(paths))
	for _, item := range paths {
		result = append(result, servicechecks.FilesystemTarget{Path: item})
	}
	return result
}

func serviceChecksResult(request domain.RunRequest, result servicechecks.AggregateResult) domain.Result {
	converted := domain.Result{SchemaVersion: domain.ResultSchemaVersion, CheckerVersion: result.CheckerVersion, RunID: request.RunID, TargetID: request.Target.ID, CheckerKey: domain.CheckerServiceChecks, Status: domain.HealthStatus(result.Status), StartedAt: result.StartedAt, CompletedAt: result.CompletedAt, DurationMillis: result.DurationMillis, Summary: result.Summary, CollectionMethod: result.CollectionMethod, Partial: result.Partial}
	for _, component := range result.Components {
		prefix := component.ComponentID
		converted.Measurements = append(converted.Measurements, domain.Measurement{Name: "component." + prefix + ".status", Value: string(component.Status)})
		if component.ErrorCode != "" {
			converted.Measurements = append(converted.Measurements, domain.Measurement{Name: "component." + prefix + ".error_code", Value: component.ErrorCode})
		}
		for key, value := range component.Measurements {
			converted.Measurements = append(converted.Measurements, domain.Measurement{Name: "component." + prefix + "." + key, Value: security.DefaultRedactor().Value(value)})
		}
		for _, finding := range component.Findings {
			converted.Findings = append(converted.Findings, domain.Finding{Code: finding.Code, Title: finding.Title, Detail: finding.Detail, Severity: domain.HealthStatus(finding.Severity)})
		}
		for _, evidence := range component.Evidence {
			converted.Evidence = append(converted.Evidence, domain.Evidence{Label: "component." + prefix + "." + evidence.Label, Value: evidence.Value})
		}
	}
	return security.DefaultRedactor().SafeResult(converted)
}
