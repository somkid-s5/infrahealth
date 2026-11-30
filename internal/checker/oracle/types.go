package oracle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// HealthStatus is the persisted vocabulary used by the Oracle checker. The
// frontend may render OK as Healthy, but HEALTHY is deliberately not a value
// in this type.
type HealthStatus string

const (
	StatusOK       HealthStatus = "OK"
	StatusWarning  HealthStatus = "WARNING"
	StatusCritical HealthStatus = "CRITICAL"
	StatusUnknown  HealthStatus = "UNKNOWN"
	OK             HealthStatus = StatusOK
	WARNING        HealthStatus = StatusWarning
	CRITICAL       HealthStatus = StatusCritical
	UNKNOWN        HealthStatus = StatusUnknown
)

// Status is kept as a small compatibility alias for callers that use the
// shorter domain term.
type Status = HealthStatus

func (s HealthStatus) Valid() bool {
	switch s {
	case StatusOK, StatusWarning, StatusCritical, StatusUnknown:
		return true
	default:
		return false
	}
}

// WorstStatus applies the product-wide precedence rule. An empty input is
// unknown because no evidence cannot be considered healthy.
func WorstStatus(statuses ...HealthStatus) HealthStatus {
	if len(statuses) == 0 {
		return StatusUnknown
	}
	best := StatusOK
	for _, status := range statuses {
		if statusRank(status) > statusRank(best) {
			best = status
		}
	}
	return best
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

// Thresholds are percentages unless the field name says otherwise.
type Thresholds struct {
	TablespaceWarningPercent  float64 `json:"tablespaceWarningPercent"`
	TablespaceCriticalPercent float64 `json:"tablespaceCriticalPercent"`
	FRAWarningPercent         float64 `json:"fraWarningPercent"`
	FRACriticalPercent        float64 `json:"fraCriticalPercent"`
	PasswordWarningDays       int     `json:"passwordWarningDays"`
	FilesystemWarningPercent  float64 `json:"filesystemWarningPercent"`
	FilesystemCriticalPercent float64 `json:"filesystemCriticalPercent"`
}

func DefaultThresholds() Thresholds {
	return Thresholds{
		TablespaceWarningPercent:  85,
		TablespaceCriticalPercent: 95,
		FRAWarningPercent:         80,
		FRACriticalPercent:        90,
		PasswordWarningDays:       15,
		FilesystemWarningPercent:  80,
		FilesystemCriticalPercent: 90,
	}
}

func (t Thresholds) withDefaults() Thresholds {
	if t == (Thresholds{}) {
		return DefaultThresholds()
	}
	return t
}

// Target is the non-secret Oracle configuration. CredentialProfileID values
// are references only; credentials are supplied to the checker at execution
// time and are never copied to Result.
type Target struct {
	ID                  string             `json:"id"`
	Name                string             `json:"name"`
	Host                string             `json:"host"`
	Port                int                `json:"port"`
	ServiceName         string             `json:"serviceName,omitempty"`
	SID                 string             `json:"sid,omitempty"`
	CredentialProfileID string             `json:"-"`
	Timeout             time.Duration      `json:"timeout"`
	Thresholds          Thresholds         `json:"thresholds"`
	SSH                 *SSHConfig         `json:"ssh,omitempty"`
	Filesystems         []FilesystemConfig `json:"filesystems,omitempty"`
	// Filesystem is accepted as a singular compatibility spelling for early
	// configuration adapters. New callers should use Filesystems.
	Filesystem []FilesystemConfig `json:"-"`
}

func (t Target) allFilesystems() []FilesystemConfig {
	filesystems := make([]FilesystemConfig, 0, len(t.Filesystems)+len(t.Filesystem))
	filesystems = append(filesystems, t.Filesystems...)
	filesystems = append(filesystems, t.Filesystem...)
	return filesystems
}

// DatabaseCredential is intentionally an input-only type. A checker result
// never contains this value or a reference to its secret fields.
type DatabaseCredential struct {
	Username string
	Password string
}

type SSHCredential struct {
	Username   string
	Password   string
	PrivateKey []byte
}

type Credentials struct {
	Database DatabaseCredential
	SSH      SSHCredential
}

type SSHConfig struct {
	Host                string `json:"host"`
	Port                int    `json:"port"`
	CredentialProfileID string `json:"-"`
	PinnedFingerprint   string `json:"pinnedFingerprint"`
}

type FilesystemConfig struct {
	Path            string  `json:"path"`
	CapacityGB      float64 `json:"capacityGB"`
	WarningPercent  float64 `json:"warningPercent,omitempty"`
	CriticalPercent float64 `json:"criticalPercent,omitempty"`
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
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

// Finding is display-safe evidence that contributes to a health conclusion.
type Finding struct {
	Code     string       `json:"code"`
	Severity HealthStatus `json:"severity"`
	Title    string       `json:"title"`
	Detail   string       `json:"detail"`
	Source   string       `json:"source,omitempty"`
}

type Diagnostic struct {
	Stage       string `json:"stage"`
	Code        string `json:"code"`
	Message     string `json:"message"`
	Recoverable bool   `json:"recoverable"`
}

type Evidence struct {
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Value  string `json:"value"`
}

// Result is the checker-local, display-safe result envelope. It is purposely
// independent of application, persistence, transport, and Wails packages.
type Result struct {
	SchemaVersion  string        `json:"schemaVersion"`
	CheckerVersion string        `json:"checkerVersion"`
	Target         TargetSummary `json:"target"`
	Status         HealthStatus  `json:"status"`
	Summary        string        `json:"summary"`
	StartedAt      time.Time     `json:"startedAt"`
	CompletedAt    time.Time     `json:"completedAt"`
	Duration       time.Duration `json:"duration"`
	Collection     Collection    `json:"collection"`
	Partial        bool          `json:"partial"`
	Findings       []Finding     `json:"findings,omitempty"`
	Diagnostics    []Diagnostic  `json:"diagnostics,omitempty"`
	Evidence       []Evidence    `json:"evidence,omitempty"`
	Measurements   Measurements  `json:"measurements"`
}

type TargetSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	ServiceName string `json:"serviceName,omitempty"`
	SID         string `json:"sid,omitempty"`
	SSHHost     string `json:"sshHost,omitempty"`
	SSHPort     int    `json:"sshPort,omitempty"`
}

type Collection struct {
	Method         string `json:"method"`
	Database       bool   `json:"database"`
	Listener       bool   `json:"listener"`
	HostFilesystem bool   `json:"hostFilesystem"`
}

type Measurements struct {
	Database    *DatabaseMeasurement    `json:"database,omitempty"`
	PDBs        []PDBMeasurement        `json:"pdbs,omitempty"`
	Tablespaces []TablespaceMeasurement `json:"tablespaces,omitempty"`
	FRA         *FRAMeasurement         `json:"fra,omitempty"`
	Accounts    []AccountMeasurement    `json:"accounts,omitempty"`
	Filesystems []FilesystemMeasurement `json:"filesystems,omitempty"`
}

type DatabaseMeasurement struct {
	Version        string `json:"version,omitempty"`
	InstanceName   string `json:"instanceName,omitempty"`
	HostName       string `json:"hostName,omitempty"`
	DatabaseName   string `json:"databaseName,omitempty"`
	DatabaseState  string `json:"databaseState,omitempty"`
	DatabaseStatus string `json:"databaseStatus,omitempty"`
	OpenMode       string `json:"openMode,omitempty"`
	DatabaseRole   string `json:"databaseRole,omitempty"`
	CDB            bool   `json:"cdb"`
}

type PDBMeasurement struct {
	ContainerID int    `json:"containerID"`
	Name        string `json:"name"`
	OpenMode    string `json:"openMode,omitempty"`
	Restricted  string `json:"restricted,omitempty"`
	OpenTime    string `json:"openTime,omitempty"`
}

type TablespaceMeasurement struct {
	Name             string  `json:"name"`
	UsedPercent      float64 `json:"usedPercent"`
	Status           string  `json:"status,omitempty"`
	Contents         string  `json:"contents,omitempty"`
	ExtentManagement string  `json:"extentManagement,omitempty"`
}

type FRAMeasurement struct {
	Name                  string  `json:"name,omitempty"`
	SpaceLimitBytes       float64 `json:"spaceLimitBytes"`
	SpaceUsedBytes        float64 `json:"spaceUsedBytes"`
	SpaceReclaimableBytes float64 `json:"spaceReclaimableBytes"`
	UsedPercent           float64 `json:"usedPercent"`
	FileCount             int     `json:"fileCount"`
}

type AccountMeasurement struct {
	Username        string `json:"username"`
	Status          string `json:"status"`
	ExpiryDate      string `json:"expiryDate,omitempty"`
	LockDate        string `json:"lockDate,omitempty"`
	DaysUntilExpiry *int   `json:"daysUntilExpiry,omitempty"`
	DaysSinceLock   *int   `json:"daysSinceLock,omitempty"`
	Profile         string `json:"profile,omitempty"`
	expiryAt        *time.Time
	lockAt          *time.Time
}

type FilesystemMeasurement struct {
	Path                 string  `json:"path"`
	Filesystem           string  `json:"filesystem,omitempty"`
	MountedOn            string  `json:"mountedOn,omitempty"`
	TotalBytes           int64   `json:"totalBytes"`
	UsedBytes            int64   `json:"usedBytes"`
	AvailableBytes       int64   `json:"availableBytes"`
	UsedPercent          float64 `json:"usedPercent"`
	CapacityGB           float64 `json:"capacityGB"`
	ConfiguredCapacityGB float64 `json:"configuredCapacityGB"`
}

// Row is the normalized shape expected from a local database adapter. The
// adapter can be backed by database/sql and any pure-Go Oracle driver.
type Row map[string]any

type Database interface {
	Ping(context.Context) error
	Query(context.Context, QuerySpec) ([]Row, error)
	Close() error
}

type DatabaseConnector interface {
	Connect(context.Context, Target, DatabaseCredential) (Database, error)
}

type DatabaseConnectorFunc func(context.Context, Target, DatabaseCredential) (Database, error)

func (f DatabaseConnectorFunc) Connect(ctx context.Context, target Target, credential DatabaseCredential) (Database, error) {
	return f(ctx, target, credential)
}

type ListenerProbe interface {
	Probe(context.Context, string, int) error
}

type ListenerProbeFunc func(context.Context, string, int) error

func (f ListenerProbeFunc) Probe(ctx context.Context, host string, port int) error {
	return f(ctx, host, port)
}

type SSHSession interface {
	ReadFilesystem(context.Context, string) (string, error)
	Close() error
}

// AllFilesystemSSHSession is optional so injected connectors can keep their
// narrow path-only behavior. The production fixed-command adapter implements
// it to preserve the legacy read-only `df -P -k` collection when no paths are
// configured.
type AllFilesystemSSHSession interface {
	ReadAllFilesystems(context.Context) (string, error)
}

type SSHConnector interface {
	Connect(context.Context, SSHConfig, SSHCredential) (SSHSession, error)
}

type SSHConnectorFunc func(context.Context, SSHConfig, SSHCredential) (SSHSession, error)

func (f SSHConnectorFunc) Connect(ctx context.Context, config SSHConfig, credential SSHCredential) (SSHSession, error) {
	return f(ctx, config, credential)
}

// ProbeError lets adapters classify failures without exposing driver error
// text in a report.
type ProbeError struct {
	Kind ErrorKind
	Err  error
}

func (e ProbeError) Error() string {
	if e.Err == nil {
		return string(e.Kind)
	}
	return e.Err.Error()
}

func (e ProbeError) Unwrap() error { return e.Err }

type ErrorKind string

const (
	ErrorAuthentication ErrorKind = "authentication"
	ErrorPrivilege      ErrorKind = "privilege"
	ErrorTimeout        ErrorKind = "timeout"
	ErrorFingerprint    ErrorKind = "fingerprint"
	ErrorListener       ErrorKind = "listener"
	ErrorUnavailable    ErrorKind = "unavailable"
	ErrorParse          ErrorKind = "parse"
	ErrorCancelled      ErrorKind = "cancelled"
	ErrorUnknown        ErrorKind = "unknown"
)

func kindOf(err error) ErrorKind {
	if err == nil {
		return ErrorUnknown
	}
	var probe ProbeError
	if errors.As(err, &probe) && probe.Kind != "" {
		return probe.Kind
	}
	var probePointer *ProbeError
	if errors.As(err, &probePointer) && probePointer != nil && probePointer.Kind != "" {
		return probePointer.Kind
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrorTimeout
	}
	if errors.Is(err, context.Canceled) {
		return ErrorCancelled
	}
	var networkError net.Error
	if errors.As(err, &networkError) {
		if networkError.Timeout() {
			return ErrorTimeout
		}
		return ErrorUnavailable
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrorUnavailable
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"authentication", "invalid username", "invalid password", "ora-01017", "login failed"} {
		if strings.Contains(message, marker) {
			return ErrorAuthentication
		}
	}
	for _, marker := range []string{"insufficient privilege", "permission denied", "ora-00942", "not authorized"} {
		if strings.Contains(message, marker) {
			return ErrorPrivilege
		}
	}
	if strings.Contains(message, "timeout") || strings.Contains(message, "timed out") || strings.Contains(message, "deadline exceeded") || strings.Contains(message, "ora-12170") || strings.Contains(message, "ora-12535") {
		return ErrorTimeout
	}
	if strings.Contains(message, "fingerprint") || strings.Contains(message, "host key") {
		return ErrorFingerprint
	}
	for _, marker := range []string{"ora-03113", "ora-03114", "ora-12541", "connection reset", "broken pipe"} {
		if strings.Contains(message, marker) {
			return ErrorUnavailable
		}
	}
	return ErrorUnknown
}
