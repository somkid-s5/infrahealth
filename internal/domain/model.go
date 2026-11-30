package domain

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	SchemaVersion       = 1
	WorkerProtocol      = 1
	ResultSchemaVersion = 1
)

type CheckerKey string

const (
	CheckerDeterministic   CheckerKey = "builtin.deterministic"
	CheckerMemory          CheckerKey = "server.memory"
	CheckerActiveDirectory CheckerKey = "active-directory"
	CheckerOracle          CheckerKey = "oracle.database"
	CheckerHardware        CheckerKey = "hardware.management"
	CheckerServiceChecks   CheckerKey = "service-checks"
)

func (k CheckerKey) Valid() bool {
	switch k {
	case CheckerDeterministic, CheckerMemory, CheckerActiveDirectory, CheckerOracle, CheckerHardware, CheckerServiceChecks:
		return true
	default:
		return false
	}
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

type TransportPolicy struct {
	VerifyTLS         bool   `json:"verifyTLS"`
	AllowInsecureHTTP bool   `json:"allowInsecureHTTP"`
	AllowInsecureTLS  bool   `json:"allowInsecureTLS"`
	CustomCAPEM       string `json:"customCAPEM,omitempty"`
	// SSHFingerprint is populated only from the application-owned, persisted
	// Target trust record. UI/configuration input must not be treated as a pin.
	SSHFingerprint string `json:"sshFingerprint,omitempty"`
	// AcceptUnknownSSHHostKeys preserves the legacy Fabric OS CLI behavior for
	// explicitly opted-in Targets. Unknown keys are accepted per connection but
	// never persisted; a configured application pin is still enforced.
	AcceptUnknownSSHHostKeys bool `json:"acceptUnknownSSHHostKeys,omitempty"`
}

var ErrInvalidSSHFingerprint = errors.New("invalid SSH host fingerprint")

// NormalizeSSHFingerprint accepts the OpenSSH SHA256 presentation used by
// x/crypto/ssh and returns one canonical, padding-free representation. Host
// fingerprints are integrity metadata, not credentials, but accepting only a
// real SHA-256 digest prevents arbitrary user text from becoming a trust pin.
func NormalizeSSHFingerprint(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 128 || strings.ContainsAny(value, "\r\n\t") {
		return "", ErrInvalidSSHFingerprint
	}
	prefix, encoded, ok := strings.Cut(value, ":")
	if !ok || !strings.EqualFold(prefix, "SHA256") || encoded == "" {
		return "", ErrInvalidSSHFingerprint
	}
	digest, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		digest, err = base64.StdEncoding.DecodeString(encoded)
	}
	if err != nil || len(digest) != 32 {
		return "", ErrInvalidSSHFingerprint
	}
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(digest), nil
}

func SSHFingerprintsEqual(left, right string) bool {
	left, leftErr := NormalizeSSHFingerprint(left)
	right, rightErr := NormalizeSSHFingerprint(right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

func DefaultTransportPolicy() TransportPolicy {
	return TransportPolicy{VerifyTLS: true}
}

type Target struct {
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	CheckerKey          CheckerKey        `json:"checkerKey"`
	Endpoint            string            `json:"endpoint"`
	Configuration       map[string]string `json:"configuration,omitempty"`
	CredentialProfileID string            `json:"credentialProfileID,omitempty"`
	Enabled             bool              `json:"enabled"`
	Transport           TransportPolicy   `json:"transport"`
	CreatedAt           time.Time         `json:"createdAt"`
	UpdatedAt           time.Time         `json:"updatedAt"`
}

type CredentialProfile struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Kind        CredentialProfileKind `json:"kind"`
	ProviderRef string                `json:"providerRef"`
	AccountHint string                `json:"accountHint,omitempty"`
	CreatedAt   time.Time             `json:"createdAt"`
	UpdatedAt   time.Time             `json:"updatedAt"`
}

// CredentialProfileKind is the small set of credential backends understood by
// the application. Keep the values stable because they are persisted in
// SQLite and passed across the Wails boundary.
type CredentialProfileKind string

const (
	CredentialKindWindows CredentialProfileKind = "Windows Credential Manager"
	CredentialKindSSH     CredentialProfileKind = "SSH key"
	CredentialKindSecret  CredentialProfileKind = "SecretStore"
)

func (k CredentialProfileKind) Valid() bool {
	switch k {
	case CredentialKindWindows, CredentialKindSSH, CredentialKindSecret:
		return true
	default:
		return false
	}
}

type Finding struct {
	Code     string          `json:"code"`
	Title    string          `json:"title"`
	Detail   string          `json:"detail"`
	Severity HealthStatus    `json:"severity"`
	Context  *FindingContext `json:"context,omitempty"`
}

type FindingContext struct {
	Actual     any    `json:"actual,omitempty"`
	Threshold  any    `json:"threshold,omitempty"`
	Unit       string `json:"unit,omitempty"`
	Comparison string `json:"comparison,omitempty"`
}

type Measurement struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
	Unit  string `json:"unit,omitempty"`
}

type Evidence struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type ResultRef struct {
	RunID    string `json:"runID"`
	TargetID string `json:"targetID"`
}

type Result struct {
	SchemaVersion    int           `json:"schemaVersion"`
	CheckerVersion   string        `json:"checkerVersion"`
	RunID            string        `json:"runID"`
	TargetID         string        `json:"targetID"`
	CheckerKey       CheckerKey    `json:"checkerKey"`
	Status           HealthStatus  `json:"status"`
	StartedAt        time.Time     `json:"startedAt"`
	CompletedAt      time.Time     `json:"completedAt"`
	DurationMillis   int64         `json:"durationMillis"`
	Summary          string        `json:"summary"`
	Findings         []Finding     `json:"findings,omitempty"`
	Measurements     []Measurement `json:"measurements,omitempty"`
	Evidence         []Evidence    `json:"evidence,omitempty"`
	CollectionMethod string        `json:"collectionMethod,omitempty"`
	Partial          bool          `json:"partial"`
}

func (r Result) Safe() Result {
	r.SchemaVersion = ResultSchemaVersion
	r.Status = NormalizeStatus(r.Status)
	if r.CheckerVersion == "" {
		r.CheckerVersion = "1"
	}
	if r.Summary == "" {
		r.Summary = "No summary provided"
	}
	for i := range r.Findings {
		if !r.Findings[i].Severity.Valid() {
			r.Findings[i].Severity = StatusUnknown
		}
	}
	return r
}

func UnknownResult(runID string, target Target, reason string, now time.Time) Result {
	if strings.TrimSpace(reason) == "" {
		reason = "No health conclusion was reached"
	}
	return Result{
		SchemaVersion:    ResultSchemaVersion,
		CheckerVersion:   "1",
		RunID:            runID,
		TargetID:         target.ID,
		CheckerKey:       target.CheckerKey,
		Status:           StatusUnknown,
		StartedAt:        now,
		CompletedAt:      now,
		Summary:          reason,
		Partial:          true,
		CollectionMethod: "worker",
	}
}

type RunState string

const (
	RunQueued      RunState = "QUEUED"
	RunRunning     RunState = "RUNNING"
	RunPersisting  RunState = "PERSISTING"
	RunCompleted   RunState = "COMPLETED"
	RunCancelled   RunState = "CANCELLED"
	RunFailed      RunState = "FAILED"
	RunInterrupted RunState = "INTERRUPTED"
)

func (s RunState) Active() bool {
	switch s {
	case RunQueued, RunRunning, RunPersisting:
		return true
	default:
		return false
	}
}

type RunScope string

const (
	ScopeTarget  RunScope = "TARGET"
	ScopeChecker RunScope = "CHECKER"
	ScopeAll     RunScope = "ALL"
)

type Run struct {
	ID            string       `json:"id"`
	Scope         RunScope     `json:"scope"`
	State         RunState     `json:"state"`
	StartedAt     time.Time    `json:"startedAt"`
	CompletedAt   time.Time    `json:"completedAt,omitempty"`
	OverallStatus HealthStatus `json:"overallStatus"`
	TargetIDs     []string     `json:"targetIDs"`
}

type RunSnapshot struct {
	Run     Run      `json:"run"`
	Targets []Target `json:"targets"`
	Results []Result `json:"results"`
}

type ProgressEvent struct {
	ProtocolVersion int          `json:"protocolVersion"`
	RunID           string       `json:"runID"`
	TargetID        string       `json:"targetID"`
	TargetName      string       `json:"targetName,omitempty"`
	CheckerKey      CheckerKey   `json:"checkerKey"`
	Phase           string       `json:"phase"`
	Message         string       `json:"message"`
	Percent         int          `json:"percent"`
	Total           int          `json:"total,omitempty"`
	Completed       int          `json:"completed,omitempty"`
	Remaining       int          `json:"remaining,omitempty"`
	PartialFailures int          `json:"partialFailures,omitempty"`
	Status          HealthStatus `json:"status,omitempty"`
	At              time.Time    `json:"at"`
}

type RunRequest struct {
	RunID         string `json:"runID"`
	Target        Target `json:"target"`
	TimeoutMS     int64  `json:"timeoutMillis"`
	CredentialRef string `json:"credentialRef,omitempty"`
}

type WorkerRequest struct {
	ProtocolVersion int        `json:"protocolVersion"`
	RequestID       string     `json:"requestID"`
	Run             RunRequest `json:"run"`
}

func NewID(prefix string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(b)
}

func Marshal(v any) ([]byte, error) {
	return json.Marshal(v)
}
