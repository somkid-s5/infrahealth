package hardware

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// SchemaVersion is the version of the normalized Hardware Management result.
// Vendor payloads are deliberately not persisted as the public result shape.
const SchemaVersion = "hardware.v1"

const CheckerVersion = "hardware/16"

// HealthStatus is the only status vocabulary used by the Hardware checker.
type HealthStatus string

const (
	StatusOK       HealthStatus = "OK"
	StatusWarning  HealthStatus = "WARNING"
	StatusCritical HealthStatus = "CRITICAL"
	StatusUnknown  HealthStatus = "UNKNOWN"
)

func (s HealthStatus) Valid() bool {
	switch s {
	case StatusOK, StatusWarning, StatusCritical, StatusUnknown:
		return true
	default:
		return false
	}
}

// WorstStatus applies the hardware checker precedence policy. UNKNOWN is
// deliberately below a known degraded state: evidence of a critical/warning
// component remains more useful than a missing optional collection.
func WorstStatus(statuses ...HealthStatus) HealthStatus {
	var worst HealthStatus
	seen := false
	for _, status := range statuses {
		if status == "" {
			continue
		}
		if !seen || statusRank(status) > statusRank(worst) {
			worst = status
		}
		seen = true
	}
	if !seen {
		return StatusUnknown
	}
	return worst
}

func statusRank(status HealthStatus) int {
	switch status {
	case StatusCritical:
		return 4
	case StatusWarning:
		return 3
	case StatusUnknown:
		return 2
	case StatusOK:
		return 1
	default:
		return 2
	}
}

type FailureKind string

const (
	FailureAuthentication FailureKind = "authentication"
	FailureTimeout        FailureKind = "timeout"
	FailureTransport      FailureKind = "transport"
	FailureMalformed      FailureKind = "malformed"
	FailureUnsupported    FailureKind = "unsupported"
	FailureMissing        FailureKind = "missing"
	FailurePolicy         FailureKind = "policy"
	FailureFingerprint    FailureKind = "fingerprint"
	FailureCancelled      FailureKind = "cancelled"
)

// Failure is display-safe. It intentionally contains no vendor response body,
// URL query, header, credential, cookie, or SSH command output.
type Failure struct {
	Kind      FailureKind `json:"kind"`
	Code      string      `json:"code"`
	Message   string      `json:"message"`
	Retryable bool        `json:"retryable"`
}

type Finding struct {
	Code     string       `json:"code"`
	Severity HealthStatus `json:"severity"`
	Summary  string       `json:"summary"`
	Detail   string       `json:"detail,omitempty"`
	Source   string       `json:"source,omitempty"`
}

type ComponentKind string

const (
	ComponentOverall     ComponentKind = "overall"
	ComponentCPU         ComponentKind = "cpu"
	ComponentMemory      ComponentKind = "memory"
	ComponentPower       ComponentKind = "power"
	ComponentFan         ComponentKind = "fan"
	ComponentTemperature ComponentKind = "temperature"
	ComponentStorage     ComponentKind = "storage"
	ComponentFirmware    ComponentKind = "firmware"
	ComponentController  ComponentKind = "controller"
	ComponentVolume      ComponentKind = "volume"
	ComponentDisk        ComponentKind = "disk"
	ComponentPort        ComponentKind = "port"
	ComponentFabric      ComponentKind = "fabric"
	ComponentEnvironment ComponentKind = "environment"
	ComponentOther       ComponentKind = "other"
)

type ComponentHealth struct {
	ID               string        `json:"id"`
	Name             string        `json:"name"`
	Kind             ComponentKind `json:"kind"`
	Status           HealthStatus  `json:"status"`
	State            string        `json:"state,omitempty"`
	Details          string        `json:"details,omitempty"`
	Source           string        `json:"source,omitempty"`
	Missing          bool          `json:"missing,omitempty"`
	Optional         bool          `json:"optional,omitempty"`
	Supported        bool          `json:"supported"`
	LinkStatus       string        `json:"link_status,omitempty"`
	Unused           bool          `json:"unused,omitempty"`
	Aliases          []string      `json:"aliases,omitempty"`
	Informational    bool          `json:"informational,omitempty"`
	HealthUnreported bool          `json:"health_unreported,omitempty"`
}

// Coverage describes health checks, not successful authentication or inventory reads.
type Coverage struct {
	ID      string       `json:"id"`
	Status  HealthStatus `json:"status"`
	Reason  string       `json:"reason,omitempty"`
	Source  string       `json:"source,omitempty"`
	Skipped bool         `json:"skipped,omitempty"`
}

type FirmwareRecord struct {
	Name    string       `json:"name"`
	Version string       `json:"version"`
	Status  HealthStatus `json:"status"`
	Source  string       `json:"source,omitempty"`
}

type Evidence struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Source string `json:"source,omitempty"`
}

type CollectionMetadata struct {
	Method            string `json:"method"`
	Protocol          string `json:"protocol"`
	EndpointCount     int    `json:"endpoint_count"`
	PageCount         int    `json:"page_count"`
	ResponseBytes     int    `json:"response_bytes"`
	Truncated         bool   `json:"truncated"`
	Authenticated     bool   `json:"authenticated"`
	TLSVerified       bool   `json:"tls_verified"`
	InsecureTransport bool   `json:"insecure_transport"`
	Fingerprint       string `json:"fingerprint,omitempty"`
}

type DeviceHealth struct {
	Status HealthStatus `json:"status"`
	Source string       `json:"source"`
}

type HardwareResult struct {
	unusedPortIDs  []string
	DeviceHealth   *DeviceHealth      `json:"device_health,omitempty"`
	Coverage       []Coverage         `json:"coverage,omitempty"`
	SchemaVersion  string             `json:"schema_version"`
	CheckerVersion string             `json:"checker_version"`
	TargetID       string             `json:"target_id"`
	TargetName     string             `json:"target_name"`
	Address        string             `json:"address"`
	Vendor         string             `json:"vendor,omitempty"`
	Model          string             `json:"model,omitempty"`
	Platform       string             `json:"platform,omitempty"`
	Management     string             `json:"management,omitempty"`
	Status         HealthStatus       `json:"status"`
	Summary        string             `json:"summary"`
	Findings       []Finding          `json:"findings,omitempty"`
	Components     []ComponentHealth  `json:"components,omitempty"`
	Inventory      map[string]string  `json:"inventory,omitempty"`
	Firmware       []FirmwareRecord   `json:"firmware,omitempty"`
	Evidence       []Evidence         `json:"evidence,omitempty"`
	Collection     CollectionMetadata `json:"collection"`
	Partial        bool               `json:"partial"`
	Missing        []string           `json:"missing,omitempty"`
	Unsupported    []string           `json:"unsupported,omitempty"`
	Failure        *Failure           `json:"failure,omitempty"`
	StartedAt      time.Time          `json:"started_at"`
	CompletedAt    time.Time          `json:"completed_at"`
	Duration       time.Duration      `json:"duration_ns"`
}

type ConnectionResult struct {
	Status        HealthStatus       `json:"status"`
	Summary       string             `json:"summary"`
	Failure       *Failure           `json:"failure,omitempty"`
	Authenticated bool               `json:"authenticated"`
	Collection    CollectionMetadata `json:"collection"`
}

type Platform string

const (
	PlatformRedfish           Platform = "redfish"
	PlatformHPEiLO            Platform = "ilo-redfish"
	PlatformLenovoXCC         Platform = "xcc-redfish"
	PlatformONTAP             Platform = "ontap"
	PlatformLenovoDE          Platform = "lenovo-de"
	PlatformLenovoThinkSystem Platform = "lenovo-thinksystem"
	PlatformPrimera           Platform = "hpe-primera"
	PlatformThreePAR          Platform = "hpe-3par"
	PlatformOracleILOM        Platform = "oracle-ilom"
	PlatformFabricOS          Platform = "fabric-os"
)

type Protocol string

const (
	ProtocolRedfish Protocol = "redfish"
	ProtocolREST    Protocol = "rest"
	ProtocolSSH     Protocol = "ssh"
)

type HTTPPolicy struct {
	AllowInsecureHTTP bool   `json:"allow_insecure_http"`
	AllowInsecureTLS  bool   `json:"allow_insecure_tls"`
	CustomCAPEM       string `json:"custom_ca_pem,omitempty"`
	Warning           string `json:"warning,omitempty"`
}

type SSHPolicy struct {
	ExpectedFingerprint   string `json:"expected_fingerprint,omitempty"`
	FirstUseConfirmed     bool   `json:"first_use_confirmed"`
	AcceptUnknownHostKeys bool   `json:"accept_unknown_host_keys"`
}

const (
	DefaultTimeout         = 20 * time.Second
	DefaultMaxPages        = 4
	DefaultMaxResponseSize = 1 << 20
	DefaultMaxItems        = 256
	MaxAllowedPages        = 32
	MaxAllowedResponseSize = 16 << 20
	MaxAllowedItems        = 4096
)

type Limits struct {
	Timeout         time.Duration
	MaxPages        int
	MaxResponseSize int
	MaxItems        int
}

func (l Limits) normalized() Limits {
	if l.Timeout <= 0 {
		l.Timeout = DefaultTimeout
	}
	if l.MaxPages <= 0 || l.MaxPages > MaxAllowedPages {
		l.MaxPages = DefaultMaxPages
	}
	if l.MaxResponseSize <= 0 || l.MaxResponseSize > MaxAllowedResponseSize {
		l.MaxResponseSize = DefaultMaxResponseSize
	}
	if l.MaxItems <= 0 || l.MaxItems > MaxAllowedItems {
		l.MaxItems = DefaultMaxItems
	}
	return l
}

type TargetConfig struct {
	OptionalNetworkWithoutAMS bool          `json:"optionalNetworkWithoutAMS,omitempty"`
	UnusedPortIDs             []string      `json:"unusedPortIds,omitempty"`
	ID                        string        `json:"id"`
	Name                      string        `json:"name"`
	Address                   string        `json:"address"`
	Platform                  Platform      `json:"platform"`
	Protocol                  Protocol      `json:"protocol"`
	CredentialProfileID       string        `json:"credential_profile_id,omitempty"`
	Timeout                   time.Duration `json:"timeout_ns"`
	MaxPages                  int           `json:"max_pages"`
	MaxResponseSize           int           `json:"max_response_size"`
	MaxItems                  int           `json:"max_items"`
	HTTP                      HTTPPolicy    `json:"http_policy"`
	SSH                       SSHPolicy     `json:"ssh_policy"`
	Enabled                   bool          `json:"enabled"`
}

func (t TargetConfig) limits() Limits {
	maxItems := t.MaxItems
	// XCC exposes individual sensors and network resources in addition to
	// aggregate health; keep a bounded but practical default for that inventory.
	if maxItems == 0 && t.Platform == PlatformLenovoXCC {
		maxItems = 512
	}
	return (Limits{Timeout: t.Timeout, MaxPages: t.MaxPages, MaxResponseSize: t.MaxResponseSize, MaxItems: maxItems}).normalized()
}

func (t TargetConfig) Validate() error {
	if strings.TrimSpace(t.ID) == "" {
		return errors.New("hardware target id is required")
	}
	if strings.TrimSpace(t.Name) == "" {
		return errors.New("hardware target name is required")
	}
	if strings.TrimSpace(t.Address) == "" {
		return errors.New("hardware target address is required")
	}
	if t.Platform == "" {
		return errors.New("hardware target platform is required")
	}
	if t.Protocol == ProtocolSSH {
		return nil
	}
	return t.HTTP.ValidateURL(t.Address)
}

func newResult(target TargetConfig, started time.Time, method string, protocol Protocol) HardwareResult {
	return HardwareResult{
		unusedPortIDs:  append([]string(nil), target.UnusedPortIDs...),
		Coverage:       requiredCoverage(target.Platform, protocol),
		SchemaVersion:  SchemaVersion,
		CheckerVersion: CheckerVersion,
		TargetID:       target.ID,
		TargetName:     target.Name,
		Address:        target.Address,
		Platform:       string(target.Platform),
		Management:     method,
		Status:         StatusUnknown,
		StartedAt:      started,
		Collection: CollectionMetadata{
			Method:            method,
			Protocol:          string(protocol),
			TLSVerified:       !target.HTTP.AllowInsecureTLS,
			InsecureTransport: target.HTTP.AllowInsecureHTTP || target.HTTP.AllowInsecureTLS || (target.SSH.AcceptUnknownHostKeys && strings.TrimSpace(target.SSH.ExpectedFingerprint) == ""),
		},
	}
}

func (r *HardwareResult) addFinding(f Finding) {
	if f.Severity == "" {
		f.Severity = StatusUnknown
	}
	for _, existing := range r.Findings {
		if existing.Code == f.Code && existing.Summary == f.Summary && existing.Source == f.Source {
			return
		}
	}
	r.Findings = append(r.Findings, f)
}

func (r *HardwareResult) addComponent(component ComponentHealth) {
	if component.Name == "" {
		component.Name = string(component.Kind)
	}
	if component.ID == "" {
		component.ID = component.Name
	}
	if !component.Supported && !component.Missing {
		component.Supported = true
	}
	for i, existing := range r.Components {
		if existing.ID == component.ID && existing.Kind == component.Kind {
			aliases := append([]string(nil), existing.Aliases...)
			for _, alias := range component.Aliases {
				addUniqueString(&aliases, alias)
			}
			if (existing.Informational && !component.Informational) || (!component.Informational && !existing.Informational && (existing.Missing || statusRank(component.Status) > statusRank(existing.Status))) {
				r.Components[i] = component
			}
			r.Components[i].Aliases = aliases
			if linkIsDown(existing.LinkStatus) || linkIsDown(component.LinkStatus) {
				r.Components[i].LinkStatus = "LinkDown"
			}
			return
		}
	}
	r.Components = append(r.Components, component)
}

func (r *HardwareResult) addMissing(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	for _, existing := range r.Missing {
		if existing == name {
			return
		}
	}
	r.Missing = append(r.Missing, name)
	r.Partial = true
}

func (r *HardwareResult) addUnsupported(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	for _, existing := range r.Unsupported {
		if existing == name {
			return
		}
	}
	r.Unsupported = append(r.Unsupported, name)
	r.Partial = true
}

func (r *HardwareResult) fail(kind FailureKind, code, message string, retryable bool) {
	r.Failure = &Failure{Kind: kind, Code: code, Message: message, Retryable: retryable}
	r.Status = StatusUnknown
	r.addFinding(Finding{Code: code, Severity: StatusUnknown, Summary: message})
}

func (r *HardwareResult) finalize(completed time.Time) {
	r.finalizeWithUnknownHealth(completed, true)
}

// Parser compatibility entry points share the strict hardware/2 policy.
func (r *HardwareResult) finalizeLegacyRedfish(completed time.Time) {
	r.finalizeKnownHealth(completed)
}

// Known degradation takes precedence over incomplete evidence.
func (r *HardwareResult) finalizeKnownHealth(completed time.Time) {
	r.finalizeWithUnknownHealth(completed, true)
}

func (r *HardwareResult) finalizeWithUnknownHealth(completed time.Time, unknownAffectsOverall bool) {
	r.applyPortPolicy(r.unusedPortIDs)
	for _, c := range r.Coverage {
		if c.Status != StatusOK && !c.Skipped {
			r.addFinding(Finding{Code: "coverage:" + c.ID, Severity: StatusUnknown, Summary: "Health check incomplete: " + c.ID, Detail: c.Reason, Source: c.Source})
		}
	}
	r.CompletedAt = completed
	if !r.StartedAt.IsZero() && !completed.IsZero() {
		r.Duration = completed.Sub(r.StartedAt)
	}
	{
		statuses := make([]HealthStatus, 0, len(r.Components))
		if r.Failure != nil || r.Partial {
			statuses = append(statuses, StatusUnknown)
		}
		for _, finding := range r.Findings {
			statuses = append(statuses, finding.Severity)
		}
		for _, firmware := range r.Firmware {
			if firmware.Status == StatusWarning || firmware.Status == StatusCritical {
				statuses = append(statuses, firmware.Status)
			}
		}
		for _, coverage := range r.Coverage {
			if coverage.Skipped {
				continue
			}
			statuses = append(statuses, coverage.Status)
			if coverage.Status != StatusOK {
				r.Partial = true
			}
		}
		for _, component := range r.Components {
			if component.Informational && component.Status != StatusWarning && component.Status != StatusCritical {
				continue
			}
			if component.Missing && component.Optional {
				continue
			}
			if (component.Kind == ComponentFirmware || component.State == "collected") && component.Status != StatusWarning && component.Status != StatusCritical {
				continue
			}
			if !unknownAffectsOverall && component.Status == StatusUnknown {
				r.Partial = true
				continue
			}
			statuses = append(statuses, component.Status)
			if component.Status == StatusUnknown {
				r.Partial = true
			}
		}
		if len(statuses) == 0 {
			r.Status = StatusUnknown
		} else {
			r.Status = WorstStatus(statuses...)
		}
	}
	if r.DeviceHealth != nil {
		r.Status = r.DeviceHealth.Status
	}
	if r.Status == "" {
		r.Status = StatusUnknown
	}
	if r.Summary == "" {
		r.Summary = summaryForResult(*r)
	}
	sort.Strings(r.Missing)
	sort.Strings(r.Unsupported)
	// Keep result ordering deterministic for reports and golden tests.
	sort.SliceStable(r.Components, func(i, j int) bool {
		if r.Components[i].Kind == r.Components[j].Kind {
			return r.Components[i].Name < r.Components[j].Name
		}
		return r.Components[i].Kind < r.Components[j].Kind
	})
	sort.SliceStable(r.Findings, func(i, j int) bool {
		if r.Findings[i].Severity != r.Findings[j].Severity {
			return statusRank(r.Findings[i].Severity) > statusRank(r.Findings[j].Severity)
		}
		return r.Findings[i].Code < r.Findings[j].Code
	})
}

func summaryForResult(r HardwareResult) string {
	parts := []string{string(r.Status)}
	if r.DeviceHealth != nil {
		parts = append(parts, r.DeviceHealth.Source)
	}
	if r.Vendor != "" || r.Model != "" {
		identity := strings.TrimSpace(strings.Join([]string{r.Vendor, r.Model}, " "))
		parts = append(parts, identity)
	}
	if len(r.Components) > 0 {
		parts = append(parts, fmt.Sprintf("%d components", len(r.Components)))
	}
	if r.Partial {
		parts = append(parts, "partial")
	}
	return strings.Join(parts, " · ")
}

func resultFromFailure(target TargetConfig, method string, protocol Protocol, started time.Time, kind FailureKind, code, message string, retryable bool) HardwareResult {
	r := newResult(target, started, method, protocol)
	r.fail(kind, code, message, retryable)
	r.finalize(started)
	return r
}

func connectionFromFailure(kind FailureKind, code, message string, retryable bool) ConnectionResult {
	return ConnectionResult{
		Status:  StatusUnknown,
		Summary: message,
		Failure: &Failure{Kind: kind, Code: code, Message: message, Retryable: retryable},
	}
}
