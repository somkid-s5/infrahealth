package servicechecks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// HealthStatus is the closed status vocabulary used by the SERVICE-CHECKS checker.
// The package intentionally keeps this contract local: the checker can be
// tested and embedded before the application/domain package is assembled.
type HealthStatus string

type Status = HealthStatus

const (
	StatusOK       HealthStatus = "OK"
	StatusWarning  HealthStatus = "WARNING"
	StatusCritical HealthStatus = "CRITICAL"
	StatusUnknown  HealthStatus = "UNKNOWN"

	OK       = StatusOK
	WARNING  = StatusWarning
	CRITICAL = StatusCritical
	UNKNOWN  = StatusUnknown
)

func (s HealthStatus) Valid() bool {
	switch s {
	case StatusOK, StatusWarning, StatusCritical, StatusUnknown:
		return true
	default:
		return false
	}
}

func (s HealthStatus) severity() int {
	switch s {
	case StatusOK:
		return 0
	case StatusUnknown:
		return 1
	case StatusWarning:
		return 2
	case StatusCritical:
		return 3
	default:
		return 1
	}
}

// AggregateStatus applies the product policy CRITICAL > WARNING > UNKNOWN >
// OK. No evidence is UNKNOWN rather than OK.
func AggregateStatus(statuses ...HealthStatus) HealthStatus {
	if len(statuses) == 0 {
		return StatusUnknown
	}
	worst := StatusOK
	for _, status := range statuses {
		if !status.Valid() {
			status = StatusUnknown
		}
		if status.severity() > worst.severity() {
			worst = status
		}
	}
	return worst
}

func NormalizeStatus(status HealthStatus) HealthStatus {
	if status.Valid() {
		return status
	}
	return StatusUnknown
}

// ValidationError is safe to show in the UI. Validation must never echo a
// credential value or a complete authenticated URL.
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

type CredentialRef struct {
	ProfileID string `json:"profileId"`
}

// TransportPolicy is deliberately per target. There is no package/global
// insecure switch.
type TransportPolicy struct {
	VerifyTLS         bool   `json:"verifyTLS"`
	AllowInsecureHTTP bool   `json:"allowInsecureHTTP"`
	AllowInsecureTLS  bool   `json:"allowInsecureTLS"`
	CustomCAPEM       string `json:"customCAPEM,omitempty"`
}

func DefaultTransportPolicy() TransportPolicy {
	return TransportPolicy{VerifyTLS: true}
}

func normalizedTransportPolicy(policy TransportPolicy) TransportPolicy {
	// A zero-value policy is treated as the secure default. Relaxing TLS or
	// allowing HTTP still requires its explicit per-Target flag.
	if !policy.VerifyTLS && !policy.AllowInsecureHTTP && !policy.AllowInsecureTLS && policy.CustomCAPEM == "" {
		policy.VerifyTLS = true
	}
	return policy
}

type TransportRisk struct {
	InsecureHTTP bool   `json:"insecureHTTP,omitempty"`
	RelaxedTLS   bool   `json:"relaxedTLS,omitempty"`
	Warning      string `json:"warning,omitempty"`
}

func (p TransportPolicy) RiskFor(endpoint string) TransportRisk {
	p = normalizedTransportPolicy(p)
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return TransportRisk{}
	}
	risk := TransportRisk{}
	if strings.EqualFold(parsed.Scheme, "http") && p.AllowInsecureHTTP {
		risk.InsecureHTTP = true
	}
	if strings.EqualFold(parsed.Scheme, "https") && p.AllowInsecureTLS {
		risk.RelaxedTLS = true
	}
	if risk.InsecureHTTP && risk.RelaxedTLS {
		risk.Warning = "This Target uses explicit insecure HTTP and relaxed TLS verification"
	} else if risk.InsecureHTTP {
		risk.Warning = "This Target uses explicit insecure HTTP"
	} else if risk.RelaxedTLS {
		risk.Warning = "This Target uses explicit relaxed TLS verification"
	}
	return risk
}

type Finding struct {
	Code     string       `json:"code"`
	Title    string       `json:"title"`
	Detail   string       `json:"detail"`
	Severity HealthStatus `json:"severity"`
}

type Evidence struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// ComponentResult is the display-safe result for one WebLogic, host, inbound,
// or bank API Target. Measurements are operational data only; secrets and raw
// protocol/session errors are intentionally not represented here.
type ComponentResult struct {
	SchemaVersion    int            `json:"schemaVersion"`
	CheckerVersion   string         `json:"checkerVersion"`
	ComponentID      string         `json:"componentId"`
	ComponentType    string         `json:"componentType"`
	TargetName       string         `json:"targetName,omitempty"`
	TargetAddress    string         `json:"targetAddress,omitempty"`
	Status           HealthStatus   `json:"status"`
	StartedAt        time.Time      `json:"startedAt"`
	CompletedAt      time.Time      `json:"completedAt"`
	DurationMillis   int64          `json:"durationMillis"`
	Summary          string         `json:"summary"`
	Findings         []Finding      `json:"findings,omitempty"`
	Measurements     map[string]any `json:"measurements,omitempty"`
	Evidence         []Evidence     `json:"evidence,omitempty"`
	CollectionMethod string         `json:"collectionMethod"`
	Partial          bool           `json:"partial"`
	ErrorCode        string         `json:"errorCode,omitempty"`
	TransportRisk    TransportRisk  `json:"transportRisk,omitempty"`
}

func (r ComponentResult) Safe() ComponentResult {
	r.SchemaVersion = 1
	if strings.TrimSpace(r.CheckerVersion) == "" {
		r.CheckerVersion = "servicechecks-1"
	}
	r.Status = NormalizeStatus(r.Status)
	r.TargetName = displaySafeText(r.TargetName)
	r.TargetAddress = displaySafeText(r.TargetAddress)
	r.Summary = displaySafeText(r.Summary)
	if r.Summary == "" {
		r.Summary = "No health conclusion was reached"
	}
	for i := range r.Findings {
		r.Findings[i].Severity = NormalizeStatus(r.Findings[i].Severity)
		r.Findings[i].Title = displaySafeText(r.Findings[i].Title)
		r.Findings[i].Detail = displaySafeText(r.Findings[i].Detail)
		r.Findings[i].Code = safeCode(r.Findings[i].Code)
	}
	for i := range r.Evidence {
		r.Evidence[i].Label = displaySafeText(r.Evidence[i].Label)
		r.Evidence[i].Value = displaySafeText(r.Evidence[i].Value)
	}
	if strings.TrimSpace(r.ErrorCode) != "" {
		r.ErrorCode = safeCode(r.ErrorCode)
	}
	r.TransportRisk.Warning = displaySafeText(r.TransportRisk.Warning)
	if r.Measurements != nil {
		safeMeasurements := make(map[string]any, len(r.Measurements))
		for key, value := range r.Measurements {
			lowerKey := strings.ToLower(key)
			if strings.Contains(lowerKey, "password") || strings.Contains(lowerKey, "passwd") || strings.Contains(lowerKey, "token") || strings.Contains(lowerKey, "secret") || strings.Contains(lowerKey, "cookie") || strings.Contains(lowerKey, "authorization") || strings.Contains(lowerKey, "private") {
				continue
			}
			safeMeasurements[displaySafeText(key)] = safeMeasurementValue(value)
		}
		r.Measurements = safeMeasurements
	}
	return r
}

type AggregateResult struct {
	SchemaVersion    int               `json:"schemaVersion"`
	CheckerVersion   string            `json:"checkerVersion"`
	CheckerKey       string            `json:"checkerKey"`
	StartedAt        time.Time         `json:"startedAt"`
	CompletedAt      time.Time         `json:"completedAt"`
	DurationMillis   int64             `json:"durationMillis"`
	Status           HealthStatus      `json:"status"`
	Summary          string            `json:"summary"`
	Components       []ComponentResult `json:"components"`
	Partial          bool              `json:"partial"`
	CollectionMethod string            `json:"collectionMethod"`
}

func (r AggregateResult) Safe() AggregateResult {
	r.SchemaVersion = 1
	if r.CheckerVersion == "" {
		r.CheckerVersion = "servicechecks-1"
	}
	if r.CheckerKey == "" {
		r.CheckerKey = "service-checks"
	}
	r.Status = NormalizeStatus(r.Status)
	r.Summary = displaySafeText(r.Summary)
	for i := range r.Components {
		r.Components[i] = r.Components[i].Safe()
	}
	return r
}

type ConnectionResult struct {
	Status           HealthStatus  `json:"status"`
	Summary          string        `json:"summary"`
	CapabilityCode   string        `json:"capabilityCode,omitempty"`
	CollectionMethod string        `json:"collectionMethod,omitempty"`
	CheckedAt        time.Time     `json:"checkedAt"`
	TransportRisk    TransportRisk `json:"transportRisk,omitempty"`
}

type HTTPResponse struct {
	StatusCode int
	Body       []byte
	Headers    map[string]string
}

type HTTPRequest struct {
	URL           string
	CredentialRef string
}

// HTTPGetter has only the GET operation. A checker cannot issue POST, PUT,
// PATCH, DELETE, or an arbitrary method through this local boundary.
type HTTPGetter interface {
	Get(context.Context, HTTPRequest) (HTTPResponse, error)
}

type HTTPGetterFunc func(context.Context, HTTPRequest) (HTTPResponse, error)

func (f HTTPGetterFunc) Get(ctx context.Context, request HTTPRequest) (HTTPResponse, error) {
	return f(ctx, request)
}

type Credential struct {
	Username   string `json:"-"`
	Password   string `json:"-"`
	Token      string `json:"-"`
	PrivateKey string `json:"-"`
}

type CredentialProvider interface {
	Resolve(context.Context, CredentialRef) (Credential, error)
}

type CredentialProviderFunc func(context.Context, CredentialRef) (Credential, error)

func (f CredentialProviderFunc) Resolve(ctx context.Context, ref CredentialRef) (Credential, error) {
	return f(ctx, ref)
}

type SSHOperation string

const (
	SSHDetectOS           SSHOperation = "host.detect-os"
	SSHHostCPU            SSHOperation = "host.cpu"
	SSHHostMemory         SSHOperation = "host.memory"
	SSHFilesystems        SSHOperation = "host.filesystems"
	SSHZFSPools           SSHOperation = "zfs.pools"
	SSHZFSDevices         SSHOperation = "zfs.devices"
	SSHHostMemorySunOS    SSHOperation = "host.memory.sunos"
	SSHHostMemoryPageSize SSHOperation = "host.memory.pagesize"
	SSHHostMemoryAIX      SSHOperation = "host.memory.aix"
	SSHFilesystemsSunOS   SSHOperation = "host.filesystems.unix"
	SSHZFSPoolsSunOS      SSHOperation = "zfs.pools.sunos"
	SSHZFSDevicesSunOS    SSHOperation = "zfs.devices.sunos"
)

var sshCommands = map[SSHOperation]string{
	SSHDetectOS:           "uname -s",
	SSHHostCPU:            "LC_ALL=C vmstat 1 3",
	SSHHostMemory:         "LC_ALL=C cat /proc/meminfo",
	SSHFilesystems:        "LC_ALL=C df -P",
	SSHZFSPools:           "LC_ALL=C zpool list -H -o name,health",
	SSHZFSDevices:         "LC_ALL=C zpool status -P",
	SSHHostMemorySunOS:    "LC_ALL=C kstat -p unix:0:system_pages:physmem unix:0:system_pages:freemem",
	SSHHostMemoryPageSize: "LC_ALL=C pagesize",
	SSHHostMemoryAIX:      "LC_ALL=C svmon -G -O unit=KB",
	SSHFilesystemsSunOS:   "LC_ALL=C df -k / /u01",
	SSHZFSPoolsSunOS:      "LC_ALL=C zpool status",
	SSHZFSDevicesSunOS:    "LC_ALL=C zpool status",
}

func AllowedSSHOperations() []SSHOperation {
	operations := make([]SSHOperation, 0, len(sshCommands))
	for operation := range sshCommands {
		operations = append(operations, operation)
	}
	sort.Slice(operations, func(i, j int) bool { return operations[i] < operations[j] })
	return operations
}

func FixedSSHCommand(operation SSHOperation) (string, bool) {
	command, ok := sshCommands[operation]
	return command, ok
}

type SSHReadClient interface {
	Run(context.Context, SSHOperation) (string, error)
}

type SSHReadClientFunc func(context.Context, SSHOperation) (string, error)

func (f SSHReadClientFunc) Run(ctx context.Context, operation SSHOperation) (string, error) {
	return f(ctx, operation)
}

type SSHFactory interface {
	Open(context.Context, HostTarget) (SSHReadClient, error)
}

type SSHFactoryFunc func(context.Context, HostTarget) (SSHReadClient, error)

func (f SSHFactoryFunc) Open(ctx context.Context, target HostTarget) (SSHReadClient, error) {
	return f(ctx, target)
}

type RemoteFile struct {
	Name    string
	Path    string
	Size    int64
	ModTime time.Time
}

type SFTPReadOnlyClient interface {
	List(context.Context, string) ([]RemoteFile, error)
	Stat(context.Context, string) (RemoteFile, error)
}

type SFTPReadOnlyClientFunc struct {
	ListFunc func(context.Context, string) ([]RemoteFile, error)
	StatFunc func(context.Context, string) (RemoteFile, error)
}

func (f SFTPReadOnlyClientFunc) List(ctx context.Context, path string) ([]RemoteFile, error) {
	if f.ListFunc == nil {
		return nil, errors.New("sftp list capability unavailable")
	}
	return f.ListFunc(ctx, path)
}

func (f SFTPReadOnlyClientFunc) Stat(ctx context.Context, path string) (RemoteFile, error) {
	if f.StatFunc == nil {
		return RemoteFile{}, errors.New("sftp stat capability unavailable")
	}
	return f.StatFunc(ctx, path)
}

type SFTPFactory interface {
	Open(context.Context, InboundFileTarget) (SFTPReadOnlyClient, error)
}

type SFTPFactoryFunc func(context.Context, InboundFileTarget) (SFTPReadOnlyClient, error)

func (f SFTPFactoryFunc) Open(ctx context.Context, target InboundFileTarget) (SFTPReadOnlyClient, error) {
	return f(ctx, target)
}

type Clock func() time.Time

func systemClock() time.Time { return time.Now() }

const (
	defaultTargetTimeout = 15 * time.Second
	maxTargetTimeout     = 5 * time.Minute
)

func boundedTimeout(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return defaultTargetTimeout
	}
	if timeout > maxTargetTimeout {
		return maxTargetTimeout
	}
	return timeout
}

func targetContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, boundedTimeout(timeout))
}

func displaySafeText(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	// Remove common secret-bearing key/value fields before anything is exposed
	// in an evidence, finding, or report field.
	secretPattern := regexp.MustCompile(`(?i)(authorization|cookie|password|passwd|token|secret|private[_ -]?key)(\s*[:=]\s*)[^\s,;]+`)
	value = secretPattern.ReplaceAllString(value, `$1$2[REDACTED]`)
	value = regexp.MustCompile(`(?i)(https?://[^\s/?#]+)(/[^\s?#]*)?([?][^\s#]*)?`).ReplaceAllStringFunc(value, func(match string) string {
		parsed, err := url.Parse(match)
		if err != nil || parsed.Host == "" {
			return match
		}
		if parsed.User != nil {
			parsed.User = url.User(parsed.User.Username())
		}
		parsed.RawQuery = ""
		parsed.Fragment = ""
		return parsed.String()
	})
	return value
}

func safeMeasurementValue(value any) any {
	switch typed := value.(type) {
	case string:
		return displaySafeText(typed)
	case []string:
		copyValue := make([]string, len(typed))
		for index, item := range typed {
			copyValue[index] = displaySafeText(item)
		}
		return copyValue
	case []any:
		copyValue := make([]any, len(typed))
		for index, item := range typed {
			copyValue[index] = safeMeasurementValue(item)
		}
		return copyValue
	case map[string]any:
		copyValue := make(map[string]any, len(typed))
		for key, item := range typed {
			lowerKey := strings.ToLower(key)
			if strings.Contains(lowerKey, "password") || strings.Contains(lowerKey, "token") || strings.Contains(lowerKey, "secret") || strings.Contains(lowerKey, "cookie") || strings.Contains(lowerKey, "authorization") || strings.Contains(lowerKey, "private") {
				continue
			}
			copyValue[displaySafeText(key)] = safeMeasurementValue(item)
		}
		return copyValue
	default:
		return value
	}
}

func safeCode(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return "unknown"
	}
	for _, runeValue := range value {
		if (runeValue < 'a' || runeValue > 'z') && (runeValue < '0' || runeValue > '9') && runeValue != '_' && runeValue != '-' && runeValue != '.' {
			return "unknown"
		}
	}
	return value
}

func displaySafeFailure(code string, err error) (string, string) {
	code = safeCode(code)
	if code == "" || code == "unknown" {
		code = "collection_failed"
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "timeout", "The read-only operation exceeded its bounded deadline"
	}
	return code, "The read-only operation could not produce reliable evidence"
}

func newComponentResult(componentType, id, name, address string, started time.Time) ComponentResult {
	return ComponentResult{
		SchemaVersion:    1,
		CheckerVersion:   "servicechecks-1",
		ComponentID:      id,
		ComponentType:    componentType,
		TargetName:       displaySafeText(name),
		TargetAddress:    displaySafeText(address),
		StartedAt:        started,
		CollectionMethod: "read-only",
		Measurements:     map[string]any{},
	}
}

func finishComponentResult(result ComponentResult, status HealthStatus, summary string, completed time.Time) ComponentResult {
	result.Status = NormalizeStatus(status)
	result.Summary = summary
	result.CompletedAt = completed
	if !result.StartedAt.IsZero() && !completed.Before(result.StartedAt) {
		result.DurationMillis = completed.Sub(result.StartedAt).Milliseconds()
	}
	return result.Safe()
}

func unknownComponent(componentType, id, name, address, code string, started, completed time.Time, partial bool) ComponentResult {
	result := newComponentResult(componentType, id, name, address, started)
	result.ErrorCode = safeCode(code)
	result.Partial = partial
	result.Findings = []Finding{{Code: result.ErrorCode, Title: "Evidence unavailable", Detail: "The read-only operation could not produce reliable evidence", Severity: StatusUnknown}}
	return finishComponentResult(result, StatusUnknown, "Evidence is unavailable for this Target", completed)
}

func hashForDisplay(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])[:12]
}

func ensureNoSecret(value string) error {
	if strings.Contains(strings.ToLower(value), "[redacted]") {
		return nil
	}
	for _, marker := range []string{"password=", "authorization:", "private_key=", "token="} {
		if strings.Contains(strings.ToLower(value), marker) {
			return fmt.Errorf("display-safe value contains a secret marker")
		}
	}
	return nil
}
