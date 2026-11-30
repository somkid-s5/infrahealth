// Package memory contains the read-only Server Memory checker.
//
// The package deliberately keeps its transport seams local. The application
// layer can adapt them to the shared worker and credential contracts without
// making the checker depend on Wails, SQLite, or frontend types.
package memory

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"strings"
	"time"
)

const (
	CheckerKey            = "server-memory"
	CheckerVersion        = "1"
	ResultSchemaVersion   = 1
	DefaultTimeout        = 30 * time.Second
	DefaultMaxOutputBytes = 64 * 1024
	DefaultHistoryLimit   = 500
	DefaultHistoryAge     = 90 * 24 * time.Hour
)

// Status is the only persisted health vocabulary used by the checker.
type Status string

const (
	StatusOK       Status = "OK"
	StatusWarning  Status = "WARNING"
	StatusCritical Status = "CRITICAL"
	StatusUnknown  Status = "UNKNOWN"
)

func (s Status) Valid() bool {
	switch s {
	case StatusOK, StatusWarning, StatusCritical, StatusUnknown:
		return true
	default:
		return false
	}
}

// Severity mirrors the common domain precedence so checker-local aggregation
// and Active Issue ordering cannot accidentally introduce a second vocabulary.
func (s Status) Severity() int {
	switch s {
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

// NormalizeStatus accepts display/legacy spellings at an adapter boundary but
// always returns one of the four persisted statuses.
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

// AggregateStatus follows the architecture-wide precedence policy.
func AggregateStatus(results []Result) Status {
	if len(results) == 0 {
		return StatusUnknown
	}
	worst := StatusOK
	for _, result := range results {
		status := result.Status
		if !status.Valid() {
			status = StatusUnknown
		}
		if statusRank(status) > statusRank(worst) {
			worst = status
		}
	}
	return worst
}

func statusRank(status Status) int {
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

type Thresholds struct {
	WarningAvailablePercent  float64 `json:"warning_available_percent"`
	CriticalAvailablePercent float64 `json:"critical_available_percent"`
}

var DefaultThresholds = Thresholds{
	WarningAvailablePercent:  25,
	CriticalAvailablePercent: 10,
}

func (t Thresholds) Validate() error {
	if math.IsNaN(t.WarningAvailablePercent) || math.IsInf(t.WarningAvailablePercent, 0) ||
		math.IsNaN(t.CriticalAvailablePercent) || math.IsInf(t.CriticalAvailablePercent, 0) {
		return errors.New("memory thresholds must be finite")
	}
	if t.CriticalAvailablePercent < 0 || t.WarningAvailablePercent > 100 ||
		t.CriticalAvailablePercent >= t.WarningAvailablePercent {
		return errors.New("critical threshold must be below warning threshold within 0-100 percent")
	}
	if t.WarningAvailablePercent < 0 || t.CriticalAvailablePercent > 100 {
		return errors.New("memory thresholds must be within 0-100 percent")
	}
	return nil
}

func ClassifyAvailablePercent(availablePercent float64, thresholds Thresholds) Status {
	if math.IsNaN(availablePercent) || math.IsInf(availablePercent, 0) || availablePercent < 0 {
		return StatusUnknown
	}
	if availablePercent < thresholds.CriticalAvailablePercent {
		return StatusCritical
	}
	if availablePercent < thresholds.WarningAvailablePercent {
		return StatusWarning
	}
	return StatusOK
}

// Classify is the convenience form used by checker callers using the legacy
// Server Memory thresholds.
func Classify(availablePercent float64) Status {
	return ClassifyAvailablePercent(availablePercent, DefaultThresholds)
}

type WindowsProtocol string

const (
	WindowsProtocolAuto  WindowsProtocol = "auto"
	WindowsProtocolDCOM  WindowsProtocol = "dcom"
	WindowsProtocolWSMan WindowsProtocol = "wsman"
)

func (p WindowsProtocol) Valid() bool {
	return p == WindowsProtocolAuto || p == WindowsProtocolDCOM || p == WindowsProtocolWSMan
}

type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Target is the non-secret checker configuration. Credential values are
// intentionally absent; CredentialRef is the only value suitable for storage.
type Target struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Host            string          `json:"host"`
	OS              string          `json:"os"`
	Port            int             `json:"port,omitempty"`
	SSHFingerprint  string          `json:"-"`
	CredentialRef   string          `json:"credential_ref,omitempty"`
	Timeout         time.Duration   `json:"-"`
	TimeoutSeconds  int             `json:"timeout_seconds,omitempty"`
	WindowsProtocol WindowsProtocol `json:"windows_protocol,omitempty"`
}

// MemoryTarget is an explicit name for adapters that do not want to use the
// generic Target name. It is an alias, so both names preserve one contract.
type MemoryTarget = Target

func (t Target) Validate() []ValidationError {
	var result []ValidationError
	if strings.TrimSpace(t.ID) == "" {
		result = append(result, ValidationError{Field: "id", Message: "Target id is required"})
	}
	if strings.TrimSpace(t.Name) == "" {
		result = append(result, ValidationError{Field: "name", Message: "Target name is required"})
	}
	host := strings.TrimSpace(t.Host)
	if host == "" {
		result = append(result, ValidationError{Field: "host", Message: "Host is required"})
	} else if strings.ContainsAny(host, "\r\n\t ") {
		result = append(result, ValidationError{Field: "host", Message: "Host must not contain whitespace or control characters"})
	}
	platform := strings.ToLower(strings.TrimSpace(t.OS))
	if platform != "windows" && platform != "linux" {
		result = append(result, ValidationError{Field: "os", Message: "OS must be windows or linux"})
	}
	if platform == "linux" {
		port := t.Port
		if port == 0 {
			port = 22
		}
		if port < 1 || port > 65535 {
			result = append(result, ValidationError{Field: "port", Message: "SSH port must be between 1 and 65535"})
		}
	}
	if platform == "windows" && !t.WindowsProtocol.Valid() && t.WindowsProtocol != "" {
		result = append(result, ValidationError{Field: "windows_protocol", Message: "Windows protocol must be auto, dcom, or wsman"})
	}
	if t.Timeout < 0 || t.TimeoutSeconds < 0 {
		result = append(result, ValidationError{Field: "timeout", Message: "Timeout must not be negative"})
	}
	return result
}

func (t Target) EffectiveTimeout() time.Duration {
	if t.Timeout > 0 {
		return t.Timeout
	}
	if t.TimeoutSeconds > 0 {
		return time.Duration(t.TimeoutSeconds) * time.Second
	}
	return DefaultTimeout
}

func (t Target) EffectivePort() int {
	if t.Port == 0 {
		return 22
	}
	return t.Port
}

type Credential struct {
	Username string `json:"username,omitempty"`
	// Password is accepted by local adapters for compatibility with the old
	// checker. It must never be copied into a Result, Snapshot, or export.
	Password string `json:"-"`
	// Secret is the preferred neutral name for a credential adapter.
	Secret string `json:"-"`
	// PrivateKey contains an input-only PEM encoded private key, when present.
	PrivateKey string `json:"-"`
}

func (c Credential) SecretValue() string {
	if c.Secret != "" {
		return c.Secret
	}
	return c.Password
}

type RunRequest struct {
	RunID            string     `json:"run_id,omitempty"`
	Target           Target     `json:"target"`
	Credential       Credential `json:"-"`
	Timeout          time.Duration
	CollectInventory bool
}

func (r RunRequest) EffectiveTimeout() time.Duration {
	if r.Timeout > 0 {
		return r.Timeout
	}
	return r.Target.EffectiveTimeout()
}

type ErrorCode string

const (
	ErrorCodeCancelled            ErrorCode = "CANCELLED"
	ErrorCodeTimeout              ErrorCode = "TIMEOUT"
	ErrorCodeCollection           ErrorCode = "COLLECTION_ERROR"
	ErrorCodeInvalidConfiguration ErrorCode = "INVALID_CONFIGURATION"
	ErrorCodeFingerprintRequired  ErrorCode = "FINGERPRINT_CONFIRMATION_REQUIRED"
	ErrorCodeFingerprintChanged   ErrorCode = "FINGERPRINT_CHANGED"
	ErrorCodeFingerprintStore     ErrorCode = "FINGERPRINT_STORE_ERROR"
	ErrorCodeOutputLimit          ErrorCode = "OUTPUT_LIMIT"
	ErrorCodeUnsupportedPlatform  ErrorCode = "UNSUPPORTED_PLATFORM"
)

type MemoryMeasurements struct {
	TotalBytes       int64   `json:"total_bytes,omitempty"`
	UsedBytes        int64   `json:"used_bytes,omitempty"`
	AvailableBytes   int64   `json:"available_bytes,omitempty"`
	FreeBytes        int64   `json:"free_bytes,omitempty"`
	TotalGB          float64 `json:"total_gb,omitempty"`
	UsedGB           float64 `json:"used_gb,omitempty"`
	AvailableGB      float64 `json:"available_gb,omitempty"`
	FreeGB           float64 `json:"free_gb,omitempty"`
	UsedPercent      float64 `json:"used_percent,omitempty"`
	AvailablePercent float64 `json:"available_percent,omitempty"`
	FreePercent      float64 `json:"free_percent,omitempty"`
}

type Finding struct {
	Code    string         `json:"code"`
	Status  Status         `json:"status"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

type Result struct {
	SchemaVersion    int                `json:"schema_version"`
	Checker          string             `json:"checker"`
	CheckerVersion   string             `json:"checker_version"`
	RunID            string             `json:"run_id,omitempty"`
	TargetID         string             `json:"target_id"`
	TargetName       string             `json:"target_name"`
	Host             string             `json:"host,omitempty"`
	OS               string             `json:"os,omitempty"`
	Status           Status             `json:"status"`
	Summary          string             `json:"summary"`
	StartedAt        time.Time          `json:"started_at,omitempty"`
	CompletedAt      time.Time          `json:"completed_at,omitempty"`
	DurationMS       int64              `json:"duration_ms"`
	Measurements     MemoryMeasurements `json:"measurements"`
	HasMeasurements  bool               `json:"has_measurements"`
	Findings         []Finding          `json:"findings,omitempty"`
	Evidence         map[string]any     `json:"evidence,omitempty"`
	CollectionMethod string             `json:"collection_method,omitempty"`
	Partial          bool               `json:"partial,omitempty"`
	ErrorCode        ErrorCode          `json:"error_code,omitempty"`
}

// MemoryResult is retained as an ergonomic alias for code migrated from the
// previous Server Memory checker.
type MemoryResult = Result

type ConnectionResult struct {
	Status           Status         `json:"status"`
	OK               bool           `json:"ok"`
	Summary          string         `json:"summary"`
	CollectionMethod string         `json:"collection_method,omitempty"`
	DurationMS       int64          `json:"duration_ms"`
	Evidence         map[string]any `json:"evidence,omitempty"`
	Finding          *Finding       `json:"finding,omitempty"`
	ErrorCode        ErrorCode      `json:"error_code,omitempty"`
}

type RunSnapshot struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id"`
	Checker       string    `json:"checker"`
	Scope         string    `json:"scope"`
	StartedAt     time.Time `json:"started_at"`
	CompletedAt   time.Time `json:"completed_at"`
	DurationMS    int64     `json:"duration_ms"`
	Status        Status    `json:"status"`
	Results       []Result  `json:"results"`
	Interrupted   bool      `json:"interrupted,omitempty"`
}

type MemoryRunSnapshot = RunSnapshot

type CommandSpec struct {
	Executable     string
	Args           []string
	Env            map[string]string
	Script         string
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

type SSHDialRequest struct {
	Host                string
	Port                int
	Username            string
	Password            string
	PrivateKey          string
	Secret              string
	CredentialRef       string
	ExpectedFingerprint string
	Timeout             time.Duration
}

type SSHSession interface {
	Fingerprint() string
	Run(context.Context, string, int) (stdout string, stderr string, err error)
	Close() error
}

type SSHDialer interface {
	Dial(context.Context, SSHDialRequest) (SSHSession, error)
}

type FingerprintStore interface {
	Get(context.Context, string) (fingerprint string, found bool, err error)
	Put(context.Context, string, string) error
}

type FingerprintConfirmer interface {
	Confirm(context.Context, Target, string) (bool, error)
}

type FingerprintConfirmFunc func(context.Context, Target, string) (bool, error)

func (f FingerprintConfirmFunc) Confirm(ctx context.Context, target Target, fingerprint string) (bool, error) {
	return f(ctx, target, fingerprint)
}

var (
	ErrFingerprintRequired = errors.New("SSH host fingerprint confirmation is required")
	ErrFingerprintChanged  = errors.New("SSH host fingerprint changed; connection blocked")
	ErrOutputLimit         = errors.New("command output exceeded the configured limit")
)

type FingerprintMismatchError struct {
	Expected  string
	Presented string
}

func (e *FingerprintMismatchError) Error() string {
	return "SSH host fingerprint changed; connection blocked"
}

func (e *FingerprintMismatchError) Unwrap() error { return ErrFingerprintChanged }

// FingerprintsMatch applies the same normalized comparison used by the
// collector's confirmation flow. Native transports use it for their pinned
// host-key callback without duplicating the confirmation semantics.
func FingerprintsMatch(expected, presented string) bool {
	return fingerprintsMatch(expected, presented)
}

func hostIsIP(host string) bool {
	return net.ParseIP(strings.TrimSpace(host)) != nil
}

func invalidTargetResult(target Target, message string) Result {
	return Result{
		SchemaVersion:  ResultSchemaVersion,
		Checker:        CheckerKey,
		CheckerVersion: CheckerVersion,
		TargetID:       target.ID,
		TargetName:     target.Name,
		Host:           target.Host,
		OS:             strings.ToLower(target.OS),
		Status:         StatusUnknown,
		Summary:        message,
		ErrorCode:      ErrorCodeInvalidConfiguration,
	}
}

func validationMessage(errors []ValidationError) string {
	if len(errors) == 0 {
		return ""
	}
	parts := make([]string, 0, len(errors))
	for _, item := range errors {
		parts = append(parts, fmt.Sprintf("%s: %s", item.Field, item.Message))
	}
	return strings.Join(parts, "; ")
}
