package checkerbridge

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/checker/oracle"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
)

type oracleChecker struct {
	checker     *oracle.Checker
	credentials credential.Provider
}

func newOracleChecker(provider credential.Provider) *oracleChecker {
	return &oracleChecker{checker: oracle.NewChecker(oracle.Dependencies{
		Database: oracle.NewPureGoDatabaseConnector(oracle.CompiledQueryCatalog{}),
		SSH:      oracle.FixedSSHAdapter{Connector: newOracleSSHConnector()},
	}), credentials: provider}
}

func (c *oracleChecker) Metadata() domain.CheckerMetadata {
	return domain.CheckerMetadata{Key: domain.CheckerOracle, DisplayName: "Oracle Database", Version: oracle.CheckerVersion}
}

func (c *oracleChecker) Validate(target domain.Target) []domain.ValidationError {
	local := oracleTarget(target)
	items := c.checker.Validate(local)
	result := make([]domain.ValidationError, 0, len(items))
	for _, item := range items {
		// A new Target must be saveable before the operator can observe its
		// host key. The Oracle checker still fails closed at connection/run
		// time when this enrollment-only validation is unresolved.
		if item.Field == "ssh.pinnedFingerprint" {
			continue
		}
		result = append(result, domain.ValidationError{Field: oracleFormField(item.Field), Code: item.Code, Message: item.Message})
	}
	return result
}

func oracleFormField(field string) string {
	switch field {
	case "host":
		return "endpoint"
	case "credentialProfileId":
		return "credentialProfileID"
	case "timeout":
		return "configuration.timeoutSeconds"
	case "serviceName", "sid", "port":
		return "configuration." + field
	case "ssh.host":
		return "configuration.sshHost"
	case "ssh.port":
		return "configuration.sshPort"
	case "ssh.credentialProfileId":
		return "configuration.sshCredentialProfileID"
	case "ssh":
		return "configuration.sshHost"
	}
	if strings.HasPrefix(field, "thresholds.") {
		return "configuration." + strings.TrimPrefix(field, "thresholds.")
	}
	if strings.HasPrefix(field, "filesystems[") {
		if strings.HasSuffix(field, ".warningPercent") {
			return "configuration.filesystemWarningPercent"
		}
		if strings.HasSuffix(field, ".criticalPercent") {
			return "configuration.filesystemCriticalPercent"
		}
		if strings.HasSuffix(field, ".capacityGB") {
			return "configuration.filesystemCapacitiesGB"
		}
		return "configuration.filesystemPaths"
	}
	return field
}

func (c *oracleChecker) TestConnection(ctx context.Context, target domain.Target) domain.ConnectionResult {
	databaseMaterial, diagnostic := resolveCredential(ctx, c.credentials, target.CredentialProfileID)
	if diagnostic.present() {
		return unknownConnection("Oracle Database", diagnostic)
	}
	return c.testConnectionWithCredentials(ctx, target, oracle.Credentials{Database: oracleDatabaseCredential(databaseMaterial)})
}

func (c *oracleChecker) TestConnectionWithCredentials(ctx context.Context, target domain.Target, material credential.Material) domain.ConnectionResult {
	if diagnostic := requireCredential(target.CredentialProfileID, material); diagnostic.present() {
		return unknownConnection("Oracle Database", diagnostic)
	}
	return c.testConnectionWithCredentials(ctx, target, oracle.Credentials{Database: oracleDatabaseCredential(material)})
}

func (c *oracleChecker) testConnectionWithCredentials(ctx context.Context, target domain.Target, credentials oracle.Credentials) domain.ConnectionResult {
	local := c.checker.TestConnection(ctx, oracleTarget(target), credentials)
	return domain.ConnectionResult{Status: domain.HealthStatus(local.Status), Summary: local.Summary, CollectionMethod: "Oracle listener + compiled SELECT catalog", CapabilityCode: oracleCapability(local), CheckedAt: time.Now().UTC()}
}

func (c *oracleChecker) Run(ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) domain.Result {
	reference := credentialReference(request)
	databaseMaterial, diagnostic := resolveCredential(ctx, c.credentials, reference)
	if diagnostic.present() {
		return unknownResult(request, oracle.CheckerVersion, "Oracle Database", diagnostic)
	}
	sshMaterial, diagnostic := c.resolveSSHMaterial(ctx, request.Target, databaseMaterial)
	if diagnostic.present() {
		return unknownResult(request, oracle.CheckerVersion, "Oracle Database", diagnostic)
	}
	local := c.checker.Run(ctx, oracleTarget(request.Target), oracle.Credentials{Database: oracleDatabaseCredential(databaseMaterial), SSH: oracleSSHCredential(sshMaterial)})
	if sink != nil {
		sink(domain.ProgressEvent{ProtocolVersion: domain.WorkerProtocol, RunID: request.RunID, TargetID: request.Target.ID, CheckerKey: domain.CheckerOracle, Phase: "completed", Message: local.Summary, Percent: 100, At: local.CompletedAt})
	}
	payload := any(nil)
	if encoded, err := json.Marshal(local.Measurements); err == nil {
		_ = json.Unmarshal(encoded, &payload)
	}
	converted := domain.Result{SchemaVersion: domain.ResultSchemaVersion, CheckerVersion: local.CheckerVersion, RunID: request.RunID, TargetID: request.Target.ID, CheckerKey: domain.CheckerOracle, Status: domain.HealthStatus(local.Status), StartedAt: local.StartedAt, CompletedAt: local.CompletedAt, DurationMillis: local.Duration.Milliseconds(), Summary: local.Summary, CollectionMethod: local.Collection.Method, Partial: local.Partial}
	if payload != nil {
		converted.Measurements = append(converted.Measurements, domain.Measurement{Name: "oracle", Value: payload})
	}
	for _, finding := range local.Findings {
		converted.Findings = append(converted.Findings, domain.Finding{Code: finding.Code, Title: finding.Title, Detail: finding.Detail, Severity: domain.HealthStatus(finding.Severity)})
	}
	for _, diagnostic := range local.Diagnostics {
		converted.Findings = append(converted.Findings, domain.Finding{
			Code:     "oracle." + diagnostic.Stage + "." + diagnostic.Code,
			Title:    "Oracle capability diagnostic",
			Detail:   diagnostic.Message,
			Severity: domain.StatusUnknown,
		})
	}
	for _, evidence := range local.Evidence {
		converted.Evidence = append(converted.Evidence, domain.Evidence{Label: evidence.Source + ":" + evidence.Name, Value: evidence.Value})
	}
	return converted.Safe()
}

func oracleCredentials(material credential.Material) oracle.Credentials {
	return oracle.Credentials{
		Database: oracleDatabaseCredential(material),
		SSH:      oracleSSHCredential(material),
	}
}

func oracleDatabaseCredential(material credential.Material) oracle.DatabaseCredential {
	return oracle.DatabaseCredential{Username: material.Username, Password: material.Password}
}

func oracleSSHCredential(material credential.Material) oracle.SSHCredential {
	return oracle.SSHCredential{Username: material.Username, Password: material.Password, PrivateKey: []byte(material.PrivateKey)}
}

func (c *oracleChecker) resolveSSHMaterial(ctx context.Context, target domain.Target, fallback credential.Material) (credential.Material, capabilityDiagnostic) {
	reference := oracleSSHCredentialReference(target)
	if reference == "" || reference == strings.TrimSpace(target.CredentialProfileID) {
		return fallback, requireCredential(reference, fallback)
	}
	if c.credentials == nil {
		return credential.Material{}, capabilityDiagnostic{code: "credential_unavailable", message: "Credential Profile material is unavailable"}
	}
	material, diagnostic := resolveCredential(ctx, c.credentials, reference)
	if diagnostic.present() {
		return credential.Material{}, diagnostic
	}
	return material, requireCredential(reference, material)
}

func oracleSSHCredentialReference(target domain.Target) string {
	configuration := target.Configuration
	return strings.TrimSpace(configurationValue(configuration, "sshCredentialProfileID", "sshCredentialProfileId", "sshCredentialRef", "sshCredentialID"))
}

func oracleTarget(target domain.Target) oracle.Target {
	configuration := target.Configuration
	host, port := splitEndpoint(target.Endpoint)
	if configuredPort, err := strconv.Atoi(configuration["port"]); err == nil && configuredPort > 0 {
		port = configuredPort
	}
	timeout := 30 * time.Second
	if raw := strings.TrimSpace(configuration["timeoutSeconds"]); raw != "" {
		timeout = 0
		if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 && seconds <= 86400 {
			timeout = time.Duration(seconds) * time.Second
		}
	}
	serviceName := configuration["serviceName"]
	sid := configuration["sid"]
	if serviceName == "" && sid == "" {
		serviceName = configuration["service"]
	}
	thresholds := oracle.DefaultThresholds()
	if value, err := strconv.ParseFloat(configuration["tablespaceWarningPercent"], 64); err == nil {
		thresholds.TablespaceWarningPercent = value
	}
	if value, err := strconv.ParseFloat(configuration["tablespaceCriticalPercent"], 64); err == nil {
		thresholds.TablespaceCriticalPercent = value
	}
	if value, err := strconv.ParseFloat(configuration["fraWarningPercent"], 64); err == nil {
		thresholds.FRAWarningPercent = value
	}
	if value, err := strconv.ParseFloat(configuration["fraCriticalPercent"], 64); err == nil {
		thresholds.FRACriticalPercent = value
	}
	if value, err := strconv.Atoi(configuration["passwordWarningDays"]); err == nil {
		thresholds.PasswordWarningDays = value
	}
	if value, err := strconv.ParseFloat(configuration["filesystemWarningPercent"], 64); err == nil {
		thresholds.FilesystemWarningPercent = value
	}
	if value, err := strconv.ParseFloat(configuration["filesystemCriticalPercent"], 64); err == nil {
		thresholds.FilesystemCriticalPercent = value
	}

	paths := splitConfigurationList(configurationValue(configuration, "filesystemPaths", "filesystems", "paths"))
	capacityValues := splitConfigurationList(configurationValue(configuration, "filesystemCapacitiesGB", "filesystemCapacityGBs", "filesystemCapacityGB", "capacitiesGB"))
	filesystems := make([]oracle.FilesystemConfig, 0, len(paths))
	for index, filesystemPath := range paths {
		capacity := 0.0
		if index < len(capacityValues) {
			capacity, _ = strconv.ParseFloat(strings.TrimSpace(capacityValues[index]), 64)
		}
		filesystems = append(filesystems, oracle.FilesystemConfig{Path: filesystemPath, CapacityGB: capacity})
	}

	sshHost := strings.TrimSpace(configurationValue(configuration, "sshHost", "sshAddress"))
	sshPort := oracleSSHPort(configurationValue(configuration, "sshPort"))
	sshFingerprint := strings.TrimSpace(configurationValue(configuration, "sshFingerprint", "pinnedSSHFingerprint"))
	if sshFingerprint == "" {
		sshFingerprint = strings.TrimSpace(target.Transport.SSHFingerprint)
	}
	sshProfile := oracleSSHCredentialReference(target)
	if sshHost == "" && (len(filesystems) > 0 || sshFingerprint != "" || sshProfile != "") {
		// Imported Oracle targets commonly store only the host-key pin and
		// credential reference. In that case SSH checks belong to the same
		// machine as the Oracle listener, as in the legacy checker.
		sshHost = host
	}
	var sshConfig *oracle.SSHConfig
	if sshHost != "" || sshFingerprint != "" || sshProfile != "" || len(filesystems) > 0 {
		sshConfig = &oracle.SSHConfig{Host: sshHost, Port: sshPort, CredentialProfileID: sshProfile, PinnedFingerprint: sshFingerprint}
	}

	return oracle.Target{ID: target.ID, Name: target.Name, Host: host, Port: port, ServiceName: serviceName, SID: sid, CredentialProfileID: target.CredentialProfileID, Timeout: timeout, Thresholds: thresholds, SSH: sshConfig, Filesystems: filesystems}
}

func oracleSSHPort(value string) int {
	if port, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && port > 0 {
		return port
	}
	return 22
}

func splitEndpoint(endpoint string) (string, int) {
	value := strings.TrimSpace(endpoint)
	value = strings.TrimPrefix(value, "https://")
	value = strings.TrimPrefix(value, "http://")
	if host, portText, found := strings.Cut(value, ":"); found {
		if port, err := strconv.Atoi(portText); err == nil {
			return host, port
		}
	}
	return value, 1521
}

func oracleCapability(result oracle.ConnectionResult) string {
	if result.Status == oracle.StatusOK {
		return ""
	}
	for _, diagnostic := range result.Diagnostics {
		if strings.HasPrefix(diagnostic.Stage, "database") && diagnostic.Code == string(oracle.ErrorUnavailable) {
			return "oracle_database_connector_unavailable"
		}
	}
	return "connection_incomplete"
}
