// Package activedirectory implements the read-only Active Directory checker.
//
// The package owns its collection seams so it can be exercised with sanitized
// command and probe adapters. Native operations use either the current Windows
// identity or isolated network logons supplied by the credential bridge.
package activedirectory

import (
	"context"
	"errors"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	CheckerKey            = "active-directory"
	CheckerVersion        = "ad-2"
	ResultSchemaVersion   = 1
	DefaultTimeout        = 5 * time.Second
	DefaultMaxOutputBytes = 128 * 1024
	DefaultMaxControllers = 256
	DefaultMaxEvidence    = 240
	DefaultWarningAge     = 60
	DefaultCriticalAge    = 180
)

// Status is the only health vocabulary that may leave this package.
type Status string

const (
	StatusOK       Status = "OK"
	StatusWarning  Status = "WARNING"
	StatusCritical Status = "CRITICAL"
	StatusUnknown  Status = "UNKNOWN"

	OK       = StatusOK
	WARNING  = StatusWarning
	CRITICAL = StatusCritical
	UNKNOWN  = StatusUnknown
)

// HealthStatus is an ergonomic compatibility alias for adapters using the
// domain terminology from the architecture document.
type HealthStatus = Status

func (s Status) Valid() bool {
	switch s {
	case StatusOK, StatusWarning, StatusCritical, StatusUnknown:
		return true
	default:
		return false
	}
}

func NormalizeStatus(value string) Status {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "OK", "HEALTHY", "PASS", "PASSED":
		return StatusOK
	case "WARNING", "WARN", "DEGRADED":
		return StatusWarning
	case "CRITICAL", "CRIT", "FAIL", "FAILED":
		return StatusCritical
	default:
		return StatusUnknown
	}
}

func statusRank(status Status) int {
	switch status {
	case StatusCritical:
		return 3
	case StatusWarning:
		return 2
	case StatusUnknown:
		return 1
	case StatusOK:
		return 0
	default:
		return 1
	}
}

// AggregateStatus applies CRITICAL > WARNING > UNKNOWN > OK. An empty set
// has no evidence and is therefore UNKNOWN.
func AggregateStatus(statuses ...Status) Status {
	if len(statuses) == 0 {
		return StatusUnknown
	}
	worst := StatusOK
	for _, status := range statuses {
		if !status.Valid() {
			status = StatusUnknown
		}
		if statusRank(status) > statusRank(worst) {
			worst = status
		}
	}
	return worst
}

// WorstStatus is retained as a convenient variadic spelling for callers that
// already use that name in other checker packages.
func WorstStatus(statuses ...Status) Status { return AggregateStatus(statuses...) }

type Thresholds struct {
	WarningReplicationAgeMinutes  int `json:"warningReplicationAgeMinutes"`
	CriticalReplicationAgeMinutes int `json:"criticalReplicationAgeMinutes"`
}

func DefaultThresholds() Thresholds {
	return Thresholds{
		WarningReplicationAgeMinutes:  DefaultWarningAge,
		CriticalReplicationAgeMinutes: DefaultCriticalAge,
	}
}

func (t Thresholds) withDefaults() Thresholds {
	defaults := DefaultThresholds()
	if t.WarningReplicationAgeMinutes <= 0 {
		t.WarningReplicationAgeMinutes = defaults.WarningReplicationAgeMinutes
	}
	if t.CriticalReplicationAgeMinutes <= 0 {
		t.CriticalReplicationAgeMinutes = defaults.CriticalReplicationAgeMinutes
	}
	return t
}

func (t Thresholds) Validate() error {
	t = t.withDefaults()
	if t.WarningReplicationAgeMinutes <= 0 {
		return errors.New("warning replication age must be greater than zero")
	}
	if t.CriticalReplicationAgeMinutes <= t.WarningReplicationAgeMinutes {
		return errors.New("critical replication age must be greater than warning age")
	}
	return nil
}

type Config struct {
	Domain                        string        `json:"domain,omitempty"`
	Controller                    string        `json:"controller,omitempty"`
	AuthenticationMode            string        `json:"authenticationMode,omitempty"`
	WarningReplicationAgeMinutes  int           `json:"warningReplicationAgeMinutes,omitempty"`
	CriticalReplicationAgeMinutes int           `json:"criticalReplicationAgeMinutes,omitempty"`
	WarningAge                    time.Duration `json:"-"`
	CriticalAge                   time.Duration `json:"-"`
	Timeout                       time.Duration `json:"timeout,omitempty"`
	TimeoutSeconds                float64       `json:"timeoutSeconds,omitempty"`
	MaxOutputBytes                int           `json:"maxOutputBytes,omitempty"`
	MaxControllers                int           `json:"maxControllers,omitempty"`
	MaxConcurrency                int           `json:"maxConcurrency,omitempty"`
	MaxEvidenceBytes              int           `json:"maxEvidenceBytes,omitempty"`
	ServiceNames                  []string      `json:"serviceNames,omitempty"`
	PowerShellExecutable          string        `json:"-"`
	RepadminExecutable            string        `json:"-"`
}

func DefaultConfig() Config {
	t := DefaultThresholds()
	return Config{
		WarningReplicationAgeMinutes:  t.WarningReplicationAgeMinutes,
		CriticalReplicationAgeMinutes: t.CriticalReplicationAgeMinutes,
		Timeout:                       DefaultTimeout,
		MaxOutputBytes:                DefaultMaxOutputBytes,
		MaxControllers:                DefaultMaxControllers,
		MaxConcurrency:                4,
		MaxEvidenceBytes:              DefaultMaxEvidence,
		ServiceNames:                  []string{"NTDS", "Netlogon", "DFSR", "LanmanServer"},
	}
}

func (c Config) normalized() Config {
	d := DefaultConfig()
	if c.WarningReplicationAgeMinutes <= 0 {
		c.WarningReplicationAgeMinutes = d.WarningReplicationAgeMinutes
	}
	if c.CriticalReplicationAgeMinutes <= 0 {
		c.CriticalReplicationAgeMinutes = d.CriticalReplicationAgeMinutes
	}
	if c.WarningAge <= 0 {
		c.WarningAge = time.Duration(c.WarningReplicationAgeMinutes) * time.Minute
	}
	if c.CriticalAge <= 0 {
		c.CriticalAge = time.Duration(c.CriticalReplicationAgeMinutes) * time.Minute
	}
	if c.Timeout <= 0 && c.TimeoutSeconds > 0 {
		c.Timeout = time.Duration(c.TimeoutSeconds * float64(time.Second))
	}
	if c.Timeout <= 0 {
		c.Timeout = d.Timeout
	}
	if c.MaxOutputBytes <= 0 {
		c.MaxOutputBytes = d.MaxOutputBytes
	}
	if c.MaxControllers <= 0 {
		c.MaxControllers = d.MaxControllers
	}
	if c.MaxConcurrency <= 0 {
		c.MaxConcurrency = d.MaxConcurrency
	}
	if c.MaxEvidenceBytes <= 0 {
		c.MaxEvidenceBytes = d.MaxEvidenceBytes
	}
	if len(c.ServiceNames) == 0 {
		c.ServiceNames = append([]string(nil), d.ServiceNames...)
	}
	return c
}

func (c Config) Validate() error {
	c = c.normalized()
	if c.WarningAge <= 0 || c.CriticalAge <= c.WarningAge {
		return errors.New("replication age thresholds are not ordered")
	}
	if c.Timeout <= 0 || c.Timeout > 5*time.Minute {
		return errors.New("timeout must be between 1ms and 5m")
	}
	if c.MaxOutputBytes < 1024 || c.MaxOutputBytes > 4*1024*1024 {
		return errors.New("max output must be between 1KiB and 4MiB")
	}
	if c.MaxControllers < 1 || c.MaxControllers > 4096 {
		return errors.New("max controllers must be between 1 and 4096")
	}
	return nil
}

type ValidationError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e ValidationError) Error() string {
	if e.Field == "" {
		return e.Message
	}
	return e.Field + ": " + e.Message
}

// Target contains only non-secret AD configuration. Passwords remain in the
// credential provider and are never part of configuration or results.
type Target struct {
	ID                     string        `json:"id"`
	Name                   string        `json:"name"`
	Domain                 string        `json:"domain,omitempty"`
	AuthenticationMode     string        `json:"authenticationMode,omitempty"`
	Controller             string        `json:"controller,omitempty"`
	Endpoint               string        `json:"endpoint,omitempty"`
	WarningReplicationAge  int           `json:"warningReplicationAgeMinutes,omitempty"`
	CriticalReplicationAge int           `json:"criticalReplicationAgeMinutes,omitempty"`
	Thresholds             Thresholds    `json:"thresholds,omitempty"`
	Timeout                time.Duration `json:"-"`
	TimeoutSeconds         int           `json:"timeoutSeconds,omitempty"`
}

func (t Target) Validate() []ValidationError {
	var result []ValidationError
	if t.AuthenticationMode != "" && t.AuthenticationMode != "current" && t.AuthenticationMode != "credential" {
		result = append(result, ValidationError{Field: "configuration.authenticationMode", Code: "invalid", Message: "Select current Windows identity or a domain Credential Profile"})
	}
	if t.AuthenticationMode == "credential" {
		if !validDomain(t.Domain) {
			result = append(result, ValidationError{Field: "configuration.domain", Code: "required", Message: "A DNS domain is required for domain Credential Profile mode"})
		}
		if !validHost(t.Controller) {
			result = append(result, ValidationError{Field: "configuration.controller", Code: "required", Message: "A Domain Controller hostname is required for domain Credential Profile mode"})
		}
	}
	if strings.TrimSpace(t.ID) == "" {
		result = append(result, ValidationError{Field: "id", Code: "required", Message: "Target id is required"})
	}
	if strings.TrimSpace(t.Name) == "" {
		result = append(result, ValidationError{Field: "name", Code: "required", Message: "Target name is required"})
	}
	if strings.ContainsAny(t.Domain, "\r\n\t ") || strings.ContainsAny(t.Controller, "\r\n\t ") {
		result = append(result, ValidationError{Field: "domain", Code: "invalid", Message: "Domain and controller must not contain whitespace or control characters"})
	}
	thresholds := t.Thresholds
	if t.WarningReplicationAge > 0 {
		thresholds.WarningReplicationAgeMinutes = t.WarningReplicationAge
	}
	if t.CriticalReplicationAge > 0 {
		thresholds.CriticalReplicationAgeMinutes = t.CriticalReplicationAge
	}
	if err := thresholds.Validate(); err != nil {
		result = append(result, ValidationError{Field: "thresholds", Code: "invalid", Message: err.Error()})
	}
	return result
}

type DomainIdentity struct {
	DNSName              string   `json:"dnsName,omitempty"`
	ForestName           string   `json:"forestName,omitempty"`
	DomainMode           string   `json:"domainMode,omitempty"`
	ForestMode           string   `json:"forestMode,omitempty"`
	PDCEmulator          string   `json:"pdcEmulator,omitempty"`
	RIDMaster            string   `json:"ridMaster,omitempty"`
	InfrastructureMaster string   `json:"infrastructureMaster,omitempty"`
	SchemaMaster         string   `json:"schemaMaster,omitempty"`
	DomainNamingMaster   string   `json:"domainNamingMaster,omitempty"`
	Sites                []string `json:"sites,omitempty"`
}

type Controller struct {
	Hostname               string `json:"hostname"`
	IPAddress              string `json:"ipAddress,omitempty"`
	Site                   string `json:"site,omitempty"`
	IsGlobalCatalog        bool   `json:"isGlobalCatalog"`
	Enabled                bool   `json:"enabled"`
	OperatingSystem        string `json:"operatingSystem,omitempty"`
	OperatingSystemVersion string `json:"operatingSystemVersion,omitempty"`
	ComputerObjectDN       string `json:"computerObjectDN,omitempty"`
}

type DomainController = Controller

type Diagnostic struct {
	Code        string `json:"code"`
	Stage       string `json:"stage"`
	Message     string `json:"message"`
	Recoverable bool   `json:"recoverable"`
}

type CapabilityDiagnostics struct {
	AuthenticationMode       string       `json:"authenticationMode,omitempty"`
	DomainJoined             bool         `json:"domainJoined"`
	Domain                   string       `json:"domain,omitempty"`
	PowerShellAvailable      bool         `json:"powerShellAvailable"`
	ActiveDirectoryAvailable bool         `json:"activeDirectoryModuleAvailable"`
	RepadminAvailable        bool         `json:"repadminAvailable"`
	PermissionReady          bool         `json:"permissionReady"`
	Diagnostics              []Diagnostic `json:"diagnostics,omitempty"`
}

func (c CapabilityDiagnostics) ReadyForDiscovery() bool {
	return (c.DomainJoined || c.AuthenticationMode == "credential") && c.PowerShellAvailable && c.ActiveDirectoryAvailable && c.PermissionReady
}

type DiscoveryResult struct {
	Domain       DomainIdentity        `json:"domain"`
	Controllers  []Controller          `json:"controllers"`
	Capabilities CapabilityDiagnostics `json:"capabilities"`
	Status       Status                `json:"status"`
	Partial      bool                  `json:"partial"`
	Diagnostics  []Diagnostic          `json:"diagnostics,omitempty"`
	Collection   CollectionMetadata    `json:"collection"`
}

type ProbeResult struct {
	Status    Status        `json:"status"`
	Known     bool          `json:"known"`
	Reachable bool          `json:"reachable"`
	Message   string        `json:"message,omitempty"`
	Duration  time.Duration `json:"duration,omitempty"`
}

type ServiceResult struct {
	Name     string        `json:"name"`
	Status   Status        `json:"status"`
	Known    bool          `json:"known"`
	Running  bool          `json:"running"`
	State    string        `json:"state,omitempty"`
	Message  string        `json:"message,omitempty"`
	Duration time.Duration `json:"duration,omitempty"`
}

type ShareResult struct {
	Name      string        `json:"name"`
	Status    Status        `json:"status"`
	Known     bool          `json:"known"`
	Available bool          `json:"available"`
	Message   string        `json:"message,omitempty"`
	Duration  time.Duration `json:"duration,omitempty"`
}

type ReplicationPartner struct {
	SourceDSA         string   `json:"sourceDSA,omitempty"`
	SourceSite        string   `json:"sourceSite,omitempty"`
	DestinationDSA    string   `json:"destinationDSA,omitempty"`
	DestinationSite   string   `json:"destinationSite,omitempty"`
	NamingContext     string   `json:"namingContext,omitempty"`
	FailureCount      int      `json:"failureCount"`
	LastFailureTime   string   `json:"lastFailureTime,omitempty"`
	LastSuccessTime   string   `json:"lastSuccessTime,omitempty"`
	LastFailureStatus string   `json:"lastFailureStatus,omitempty"`
	AgeMinutes        *float64 `json:"ageMinutes,omitempty"`
}

type ReplicationEvidence struct {
	Available           bool                 `json:"available"`
	Partial             bool                 `json:"partial"`
	Failures            int                  `json:"failures"`
	Partners            int                  `json:"partners"`
	LargestDeltaMinutes *float64             `json:"largestDeltaMinutes,omitempty"`
	OldestSuccess       *time.Time           `json:"oldestSuccess,omitempty"`
	Details             []ReplicationPartner `json:"details,omitempty"`
	Diagnostic          string               `json:"diagnostic,omitempty"`
}

type Finding struct {
	Code     string `json:"code"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Severity Status `json:"severity"`
}

type CollectionMetadata struct {
	Method      string    `json:"method"`
	StartedAt   time.Time `json:"startedAt,omitempty"`
	CompletedAt time.Time `json:"completedAt,omitempty"`
	DurationMS  int64     `json:"durationMillis,omitempty"`
	Partial     bool      `json:"partial"`
	Capability  string    `json:"capability,omitempty"`
}

type ControllerResult struct {
	SchemaVersion         int                      `json:"schemaVersion"`
	CheckerVersion        string                   `json:"checkerVersion"`
	Controller            Controller               `json:"controller"`
	Status                Status                   `json:"status"`
	Summary               string                   `json:"summary"`
	StartedAt             time.Time                `json:"startedAt"`
	CompletedAt           time.Time                `json:"completedAt"`
	Duration              time.Duration            `json:"duration"`
	LDAP                  ProbeResult              `json:"ldap"`
	SMB                   ProbeResult              `json:"smb"`
	LDAPOK                *bool                    `json:"ldapOk,omitempty"`
	SMBOK                 *bool                    `json:"smbOk,omitempty"`
	SYSVOLOK              *bool                    `json:"sysvolOk,omitempty"`
	NETLOGONOK            *bool                    `json:"netlogonOk,omitempty"`
	Services              map[string]ServiceResult `json:"services,omitempty"`
	Shares                map[string]ShareResult   `json:"shares,omitempty"`
	Replication           ReplicationEvidence      `json:"replication"`
	DNS                   *DNSHealth               `json:"dns,omitempty"`
	TimeSync              *TimeHealth              `json:"timeSync,omitempty"`
	ReplicationFailures   *int                     `json:"replicationFailures,omitempty"`
	ReplicationAgeMinutes *float64                 `json:"replicationAgeMinutes,omitempty"`
	ReplicationPartners   int                      `json:"replicationPartners"`
	ReplicationDetails    []ReplicationPartner     `json:"replicationDetails,omitempty"`
	Findings              []Finding                `json:"findings,omitempty"`
	Evidence              []Evidence               `json:"evidence,omitempty"`
	CollectionMethod      string                   `json:"collectionMethod"`
	Partial               bool                     `json:"partial"`
	ErrorCode             string                   `json:"errorCode,omitempty"`
}

type ADHealthResult = ControllerResult
type Result = ControllerResult

type Evidence struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type RunResult struct {
	SchemaVersion  int                   `json:"schemaVersion"`
	CheckerVersion string                `json:"checkerVersion"`
	Domain         DomainIdentity        `json:"domain"`
	Capabilities   CapabilityDiagnostics `json:"capabilities"`
	Controllers    []ControllerResult    `json:"controllers"`
	Status         Status                `json:"status"`
	Summary        string                `json:"summary"`
	StartedAt      time.Time             `json:"startedAt"`
	CompletedAt    time.Time             `json:"completedAt"`
	Duration       time.Duration         `json:"duration"`
	Partial        bool                  `json:"partial"`
	Collection     CollectionMetadata    `json:"collection"`
}

type Clock func() time.Time

type CommandSpec struct {
	Executable     string
	Args           []string
	Environment    map[string]string
	MaxOutputBytes int
}

type ProcessResult struct {
	ExitCode  int
	Stdout    string
	Stderr    string
	Truncated bool
}

type CommandRunner interface {
	Run(context.Context, CommandSpec) (ProcessResult, error)
}

type CommandRunnerFunc func(context.Context, CommandSpec) (ProcessResult, error)

func (f CommandRunnerFunc) Run(ctx context.Context, spec CommandSpec) (ProcessResult, error) {
	return f(ctx, spec)
}

type TCPProber interface {
	Probe(context.Context, string, int) ProbeResult
}

type TCPProbeFunc func(context.Context, string, int) ProbeResult

func (f TCPProbeFunc) Probe(ctx context.Context, host string, port int) ProbeResult {
	return f(ctx, host, port)
}

type ServiceProber interface {
	ProbeService(context.Context, string, string) ServiceResult
}

type ServiceProbeFunc func(context.Context, string, string) ServiceResult

func (f ServiceProbeFunc) ProbeService(ctx context.Context, host, service string) ServiceResult {
	return f(ctx, host, service)
}

type ShareProber interface {
	ProbeShare(context.Context, string, string) ShareResult
}

type ShareProbeFunc func(context.Context, string, string) ShareResult

func (f ShareProbeFunc) ProbeShare(ctx context.Context, host, share string) ShareResult {
	return f(ctx, host, share)
}

type ReplicationCollector interface {
	Collect(context.Context, string) (ReplicationEvidence, error)
}

type ReplicationCollectorFunc func(context.Context, string) (ReplicationEvidence, error)

func (f ReplicationCollectorFunc) Collect(ctx context.Context, host string) (ReplicationEvidence, error) {
	return f(ctx, host)
}

var (
	ErrMalformedOutput = errors.New("active directory output was malformed")
	ErrOutputLimit     = errors.New("active directory command output exceeded its bound")
)

var hostPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9.-]{0,252})$`)

func validHost(value string) bool {
	value = strings.TrimSuffix(strings.TrimSpace(value), ".")
	return hostPattern.MatchString(value) && !strings.Contains(value, "..")
}

func sortedServiceNames(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }
