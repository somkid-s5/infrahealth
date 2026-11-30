package activedirectory

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
)

type ConnectionResult struct {
	Status           Status                `json:"status"`
	Summary          string                `json:"summary"`
	CapabilityCode   string                `json:"capabilityCode,omitempty"`
	CollectionMethod string                `json:"collectionMethod,omitempty"`
	CheckedAt        time.Time             `json:"checkedAt"`
	Capabilities     CapabilityDiagnostics `json:"capabilities"`
}

type RunRequest struct {
	RunID     string
	Target    Target
	Timeout   time.Duration
	StartedAt time.Time
}

type Dependencies struct {
	Commands    CommandRunner
	Probes      Probes
	Replication ReplicationCollector
	Clock       Clock
	DNSProbe    func(context.Context, string, string) *DNSHealth
	TimeProbe   func(context.Context, string) *TimeHealth
}

type Checker struct {
	Config      Config
	Commands    CommandRunner
	Probes      Probes
	Replication ReplicationCollector
	Clock       Clock
	DNSProbe    func(context.Context, string, string) *DNSHealth
	TimeProbe   func(context.Context, string) *TimeHealth
}

func NewChecker(dependencies ...Dependencies) *Checker {
	config := DefaultConfig()
	var dependency Dependencies
	if len(dependencies) > 0 {
		dependency = dependencies[0]
	}
	commands := dependency.Commands
	if commands == nil {
		commands = NewNativeCommandRunner()
	}
	return &Checker{
		Config:      config,
		Commands:    commands,
		Probes:      dependency.Probes,
		Replication: dependency.Replication,
		Clock:       dependency.Clock,
		DNSProbe:    dependency.DNSProbe,
		TimeProbe:   dependency.TimeProbe,
	}
}

func NewCheckerWithConfig(config Config, dependencies Dependencies) *Checker {
	checker := NewChecker(dependencies)
	checker.Config = config.normalized()
	return checker
}

func (c *Checker) Metadata() domain.CheckerMetadata {
	return domain.CheckerMetadata{Key: domain.CheckerActiveDirectory, DisplayName: "Active Directory", Version: CheckerVersion}
}

func (c *Checker) Validate(target Target) []ValidationError {
	return target.Validate()
}

func (c *Checker) TestConnection(ctx context.Context, target Target) ConnectionResult {
	now := time.Now()
	if c != nil && c.Clock != nil {
		now = c.Clock()
	}
	config := c.Config.normalized()
	config.Controller = target.Controller
	config.AuthenticationMode = target.AuthenticationMode
	if target.TimeoutSeconds > 0 {
		config.Timeout = time.Duration(target.TimeoutSeconds) * time.Second
	} else if target.AuthenticationMode == "credential" {
		config.Timeout = 30 * time.Second
	}
	if target.Domain != "" {
		config.Domain = target.Domain
	}
	capabilities := NewPowerShellCollector(c.Commands, config).Capabilities(ctx)
	status := StatusUnknown
	code := "capability_unavailable"
	if capabilities.ReadyForDiscovery() {
		status = StatusOK
		code = "ready"
	}
	return ConnectionResult{
		Status:           status,
		Summary:          connectionSummary(capabilities, status),
		CapabilityCode:   code,
		CollectionMethod: "PowerShell capability diagnostics",
		CheckedAt:        now,
		Capabilities:     capabilities,
	}
}

func (c *Checker) Run(ctx context.Context, request RunRequest) RunResult {
	config := c.Config.normalized()
	config.Controller = request.Target.Controller
	config.AuthenticationMode = request.Target.AuthenticationMode
	if request.Timeout > 0 {
		config.Timeout = request.Timeout
	}
	if request.Target.Domain != "" {
		config.Domain = request.Target.Domain
	}
	if request.Target.WarningReplicationAge > 0 {
		config.WarningReplicationAgeMinutes = request.Target.WarningReplicationAge
		config.WarningAge = time.Duration(request.Target.WarningReplicationAge) * time.Minute
	}
	if request.Target.CriticalReplicationAge > 0 {
		config.CriticalReplicationAgeMinutes = request.Target.CriticalReplicationAge
		config.CriticalAge = time.Duration(request.Target.CriticalReplicationAge) * time.Minute
	}
	clock := c.Clock
	if clock == nil {
		clock = time.Now
	}
	started := request.StartedAt
	if started.IsZero() {
		started = clock()
	}
	commands := c.Commands
	if commands == nil {
		commands = NewNativeCommandRunner()
	}
	collector := NewPowerShellCollector(commands, config)
	discovery := collector.Discover(ctx)
	probes := c.Probes
	if probes.TCP == nil && probes.Services == nil && probes.Shares == nil {
		probes = DefaultProbes(commands, config)
	}
	replication := c.Replication
	if replication == nil {
		replication = NewRepadminCollector(commands, config)
	}
	results := AssessControllers(ctx, discovery.Controllers, config, probes, replication, clock)
	dnsProbe := c.DNSProbe
	if dnsProbe == nil {
		dnsProbe = checkDNS
	}
	timeProbe := c.TimeProbe
	if timeProbe == nil {
		timeProbe = checkTime
	}
	for i := range results {
		dnsCtx, dnsCancel := context.WithTimeout(ctx, 3*time.Second)
		results[i].DNS = dnsProbe(dnsCtx, discovery.Domain.DNSName, results[i].Controller.Hostname)
		dnsCancel()
		timeCtx, timeCancel := context.WithTimeout(ctx, 3*time.Second)
		results[i].TimeSync = timeProbe(timeCtx, results[i].Controller.Hostname)
		timeCancel()
		if c.TimeProbe == nil {
			statusCtx, statusCancel := context.WithTimeout(ctx, 8*time.Second)
			readTimeStatus(statusCtx, commands, results[i].Controller.Hostname, results[i].TimeSync)
			statusCancel()
		}
		results[i].Status = AggregateStatus(results[i].Status, results[i].DNS.Status, results[i].TimeSync.Status)
		if results[i].DNS.Status == StatusUnknown || results[i].TimeSync.Status == StatusUnknown {
			results[i].Partial = true
		}
	}
	completed := clock()
	if len(results) == 0 {
		return RunResult{
			SchemaVersion:  ResultSchemaVersion,
			CheckerVersion: CheckerVersion,
			Domain:         discovery.Domain,
			Capabilities:   discovery.Capabilities,
			Status:         StatusUnknown,
			Summary:        discoverySummary(discovery),
			StartedAt:      started,
			CompletedAt:    completed,
			Duration:       completed.Sub(started),
			Partial:        true,
			Collection:     discovery.Collection,
		}
	}
	return BuildRunResult(discovery, results, started, completed)
}

// DomainChecker adapts the local checker seam to the foundation's shared
// domain.Checker contract without making collection logic depend on it.
type DomainChecker struct{ checker *Checker }

func NewDomainChecker(dependencies ...Dependencies) *DomainChecker {
	return &DomainChecker{checker: NewChecker(dependencies...)}
}

func (c *DomainChecker) Metadata() domain.CheckerMetadata {
	return c.checker.Metadata()
}

func (c *DomainChecker) Validate(target domain.Target) []domain.ValidationError {
	local := targetFromDomain(target)
	validation := c.checker.Validate(local)
	result := make([]domain.ValidationError, 0, len(validation))
	for _, item := range validation {
		result = append(result, domain.ValidationError{Field: item.Field, Code: item.Code, Message: item.Message})
	}
	if local.AuthenticationMode == "credential" && strings.TrimSpace(target.CredentialProfileID) == "" {
		result = append(result, domain.ValidationError{Field: "credentialProfileID", Code: "required", Message: "Select a domain username/password Credential Profile"})
	}
	return result
}

func (c *DomainChecker) TestConnection(ctx context.Context, target domain.Target) domain.ConnectionResult {
	result := c.checker.TestConnection(ctx, targetFromDomain(target))
	return domain.ConnectionResult{Status: domain.HealthStatus(result.Status), Summary: result.Summary, CapabilityCode: result.CapabilityCode, CollectionMethod: result.CollectionMethod, CheckedAt: result.CheckedAt}
}

func (c *DomainChecker) Run(ctx context.Context, request domain.RunRequest, sink func(domain.ProgressEvent)) domain.Result {
	if sink == nil {
		sink = func(domain.ProgressEvent) {}
	}
	local := c.checker.Run(ctx, RunRequest{RunID: request.RunID, Target: targetFromDomain(request.Target), Timeout: time.Duration(request.TimeoutMS) * time.Millisecond})
	for _, result := range local.Controllers {
		sink(domain.ProgressEvent{ProtocolVersion: domain.WorkerProtocol, RunID: request.RunID, TargetID: request.Target.ID, CheckerKey: domain.CheckerActiveDirectory, Phase: "controller", Message: result.Summary, Percent: 100, At: result.CompletedAt})
	}
	return toDomainResult(request, local)
}

func targetFromDomain(target domain.Target) Target {
	local := Target{ID: target.ID, Name: target.Name, Endpoint: target.Endpoint}
	local.Domain = target.Endpoint
	if target.Configuration != nil {
		local.AuthenticationMode = strings.ToLower(strings.TrimSpace(target.Configuration["authenticationMode"]))
		local.Domain = target.Configuration["domain"]
		local.Controller = target.Configuration["controller"]
		local.WarningReplicationAge, _ = strconv.Atoi(target.Configuration["warningReplicationAgeMinutes"])
		local.CriticalReplicationAge, _ = strconv.Atoi(target.Configuration["criticalReplicationAgeMinutes"])
		local.TimeoutSeconds, _ = strconv.Atoi(target.Configuration["timeoutSeconds"])
	}
	if local.Domain == "" && target.Endpoint != "" && local.AuthenticationMode != "credential" {
		local.Domain = target.Endpoint
	}
	return local
}

func toDomainResult(request domain.RunRequest, run RunResult) domain.Result {
	completed := run.CompletedAt
	started := run.StartedAt
	result := domain.Result{
		SchemaVersion:    domain.ResultSchemaVersion,
		CheckerVersion:   CheckerVersion,
		RunID:            request.RunID,
		TargetID:         request.Target.ID,
		CheckerKey:       domain.CheckerActiveDirectory,
		Status:           domain.HealthStatus(run.Status),
		StartedAt:        started,
		CompletedAt:      completed,
		DurationMillis:   run.Duration.Milliseconds(),
		Summary:          SafeText(run.Summary, DefaultMaxEvidence),
		CollectionMethod: "PowerShell/RSAT + TCP/share probes + repadmin /showrepl",
		Partial:          run.Partial,
	}
	for _, controller := range run.Controllers {
		result.Findings = append(result.Findings, domain.Finding{
			Code:     SafeText(controller.Controller.Hostname, 253),
			Title:    "Active Directory controller",
			Detail:   SafeText(controller.Summary, DefaultMaxEvidence),
			Severity: domain.HealthStatus(controller.Status),
			Context:  controllerFindingContext(controller, run.Domain),
		})
		result.Measurements = append(result.Measurements, domain.Measurement{Name: controller.Controller.Hostname, Value: controller.Replication, Unit: "replication"})
	}
	if result.Summary == "" {
		result.Summary = "No health conclusion was reached"
	}
	return result.Safe()
}

func controllerFindingContext(result ControllerResult, identity DomainIdentity) *domain.FindingContext {
	actual := map[string]any{
		"controller":             SafeText(result.Controller.Hostname, 253),
		"address":                SafeText(result.Controller.IPAddress, 64),
		"domainDNSName":          SafeText(identity.DNSName, 253),
		"site":                   SafeText(result.Controller.Site, 128),
		"globalCatalog":          result.Controller.IsGlobalCatalog,
		"enabled":                result.Controller.Enabled,
		"operatingSystem":        SafeText(result.Controller.OperatingSystem, 253),
		"operatingSystemVersion": SafeText(result.Controller.OperatingSystemVersion, 128),
		"computerObjectDN":       SafeText(result.Controller.ComputerObjectDN, 1024),
		"ldap":                   string(result.LDAP.Status),
		"smb":                    string(result.SMB.Status),
		"partial":                result.Partial,
	}
	if result.DNS != nil {
		actual["dnsCheck"] = map[string]any{"status": string(result.DNS.Status), "resolver": result.DNS.Resolver, "host": result.DNS.Host, "ldap": result.DNS.LDAP, "kerberos": result.DNS.Kerberos}
	}
	if result.TimeSync != nil {
		actual["timeSync"] = map[string]any{"status": string(result.TimeSync.Status), "reference": result.TimeSync.Reference, "offsetSeconds": result.TimeSync.OffsetSeconds, "message": result.TimeSync.Message, "source": result.TimeSync.Source, "lastSync": result.TimeSync.LastSync, "service": result.TimeSync.Service}
	}
	if len(result.Services) > 0 {
		services := make(map[string]any, len(result.Services))
		for name, service := range result.Services {
			services[SafeText(name, 64)] = map[string]any{
				"known":   service.Known,
				"running": service.Running,
				"state":   SafeText(service.State, 64),
			}
		}
		actual["services"] = services
	}
	if share, ok := result.Shares["SYSVOL"]; ok {
		actual["sysvol"] = string(share.Status)
	}
	if share, ok := result.Shares["NETLOGON"]; ok {
		actual["netlogon"] = string(share.Status)
	}
	if result.ReplicationFailures != nil {
		actual["replicationFailures"] = *result.ReplicationFailures
	} else if result.Replication.Available {
		actual["replicationFailures"] = result.Replication.Failures
	}
	if result.ReplicationAgeMinutes != nil {
		actual["replicationAgeMinutes"] = *result.ReplicationAgeMinutes
	} else if result.Replication.LargestDeltaMinutes != nil {
		actual["replicationAgeMinutes"] = *result.Replication.LargestDeltaMinutes
	}
	if result.Replication.Available || result.ReplicationPartners > 0 {
		actual["replicationPartners"] = result.ReplicationPartners
	}
	return &domain.FindingContext{Actual: actual}
}

func connectionSummary(capabilities CapabilityDiagnostics, status Status) string {
	if status == StatusOK {
		if capabilities.AuthenticationMode == "credential" {
			return "Domain Credential Profile authenticated successfully against the configured Domain Controller"
		}
		return "Current Windows identity is ready for read-only Active Directory discovery"
	}
	if len(capabilities.Diagnostics) == 0 {
		return "Active Directory capability evidence is unavailable"
	}
	parts := make([]string, 0, len(capabilities.Diagnostics))
	for _, diagnostic := range capabilities.Diagnostics {
		parts = append(parts, diagnostic.Message)
	}
	return SafeText(strings.Join(parts, "; "), DefaultMaxEvidence)
}

func discoverySummary(discovery DiscoveryResult) string {
	if len(discovery.Diagnostics) == 0 {
		return "No domain-controller evidence was discovered"
	}
	parts := make([]string, 0, len(discovery.Diagnostics))
	for _, diagnostic := range discovery.Diagnostics {
		parts = append(parts, diagnostic.Message)
	}
	return SafeText(fmt.Sprintf("Active Directory discovery unavailable: %s", strings.Join(parts, "; ")), DefaultMaxEvidence)
}
