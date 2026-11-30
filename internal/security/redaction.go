// Package security provides display-safe boundaries for local artifacts. It
// is intentionally usable by reports, coordinator diagnostics, and future
// persistence/IPC adapters without importing Wails or a particular checker.
package security

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/infrahealth/desktop/internal/domain"
)

const Redacted = "[REDACTED]"

type Redactor struct {
	secrets []string
}

func NewRedactor(secrets ...string) Redactor {
	unique := make(map[string]struct{}, len(secrets))
	clean := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		if strings.TrimSpace(secret) == "" || len(secret) < 3 {
			continue
		}
		if _, exists := unique[secret]; exists {
			continue
		}
		unique[secret] = struct{}{}
		clean = append(clean, secret)
	}
	sort.Slice(clean, func(i, j int) bool { return len(clean[i]) > len(clean[j]) })
	return Redactor{secrets: clean}
}

func DefaultRedactor() Redactor { return NewRedactor() }

var (
	secretKeyReplacer = strings.NewReplacer("-", "", "_", "", " ", "", ".", "")
	assignmentSecret  = regexp.MustCompile(`(?i)\b(password|passwd|pwd|token|secret|api[-_]?key|authorization|cookie|passphrase|private[-_]?key)\b(\s*[:=]\s*)("[^"]*"|'[^']*'|[^,;\s]+)`)
	bearerSecret      = regexp.MustCompile(`(?i)\bBearer\s+[^\s,;]+`)
	basicSecret       = regexp.MustCompile(`(?i)\bBasic\s+[A-Za-z0-9+/=]+`)
	querySecret       = regexp.MustCompile(`(?i)([?&](?:password|passwd|pwd|token|secret|api[-_]?key|access[-_]?token|session[-_]?id)=)[^&\s]+`)
	privateKeyPEM     = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	processSecretArg  = regexp.MustCompile(`(?i)(^|[-_])(password|passwd|pwd|token|secret|cookie|authorization|private[-_]?key|credential|api[-_]?key|passphrase)(=|$)`)
)

// String redacts both known marker values and common credential-bearing text
// forms. A caller should provide known secret values whenever it has them;
// shape-based redaction is a second line for diagnostics and logs.
func (r Redactor) String(value string) string {
	for _, secret := range r.secrets {
		value = replaceFold(value, secret, Redacted)
	}
	if strings.Contains(value, "-----BEGIN ") {
		value = privateKeyPEM.ReplaceAllString(value, Redacted)
	}
	if strings.Contains(value, "=") && strings.ContainsAny(value, "?&") {
		value = querySecret.ReplaceAllString(value, `${1}`+Redacted)
	}
	if strings.ContainsAny(value, "bB") && strings.ContainsAny(value, " \t\n\r\f") {
		lower := strings.ToLower(value)
		if strings.Contains(lower, "bearer") {
			value = bearerSecret.ReplaceAllString(value, Redacted)
		}
		// RE2's case-insensitive s also matches the Unicode long s.
		if strings.Contains(lower, "basic") || strings.Contains(lower, "baſic") {
			value = basicSecret.ReplaceAllString(value, Redacted)
		}
	}
	if strings.ContainsAny(value, ":=") {
		value = assignmentSecret.ReplaceAllString(value, `${1}${2}`+Redacted)
	}
	return value
}

func replaceFold(value, old, replacement string) string {
	if old == "" {
		return value
	}
	lowerValue := strings.ToLower(value)
	lowerOld := strings.ToLower(old)
	for {
		index := strings.Index(lowerValue, lowerOld)
		if index < 0 {
			return value
		}
		value = value[:index] + replacement + value[index+len(old):]
		lowerValue = strings.ToLower(value)
	}
}

func isSecretKey(key string) bool {
	normalized := strings.ToLower(secretKeyReplacer.Replace(key))
	for _, part := range []string{
		"password", "passwd", "pwd", "token", "secret", "authorization", "cookie",
		"privatekey", "passphrase", "credential", "apikey", "clientsecret",
	} {
		if strings.Contains(normalized, part) {
			return true
		}
	}
	return false
}

// Value recursively redacts JSON-compatible values. It round-trips structs so
// callers can pass domain results, worker envelopes, or frontend payloads
// without writing separate secret scrubbers for each type.
func (r Redactor) Value(value any) any {
	encoded, err := json.Marshal(value)
	if err != nil {
		return Redacted
	}
	var decoded any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return Redacted
	}
	return r.value(decoded)
}

func (r Redactor) value(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, nested := range typed {
			if isSecretKey(key) {
				result[key] = Redacted
				continue
			}
			result[key] = r.value(nested)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for i, nested := range typed {
			result[i] = r.value(nested)
		}
		return result
	case string:
		return r.String(typed)
	default:
		return typed
	}
}

func (r Redactor) JSON(value any) ([]byte, error) {
	return json.Marshal(r.Value(value))
}

func (r Redactor) JSONIndent(value any) ([]byte, error) {
	return json.MarshalIndent(r.Value(value), "", "  ")
}

func (r Redactor) Error(err error) string {
	if err == nil {
		return ""
	}
	return r.String(err.Error())
}

// SafeTarget, SafeResult, and SafeSnapshot keep the domain shape stable while
// scrubbing all display-safe fields before a repository or report adapter sees
// them.
func (r Redactor) SafeTarget(target domain.Target) domain.Target {
	target.Name = r.String(target.Name)
	target.Endpoint = r.String(target.Endpoint)
	target.CredentialProfileID = r.String(target.CredentialProfileID)
	configuration := target.Configuration
	target.Configuration = make(map[string]string, len(configuration))
	for key, value := range configuration {
		if isSecretKey(key) {
			target.Configuration[key] = Redacted
		} else {
			target.Configuration[key] = r.String(value)
		}
	}
	target.Transport.CustomCAPEM = r.String(target.Transport.CustomCAPEM)
	target.Transport.SSHFingerprint = r.String(target.Transport.SSHFingerprint)
	return target
}

func (r Redactor) SafeResult(result domain.Result) domain.Result {
	result.RunID = r.String(result.RunID)
	result.TargetID = r.String(result.TargetID)
	result.CheckerVersion = r.String(result.CheckerVersion)
	result.CheckerKey = domain.CheckerKey(r.String(string(result.CheckerKey)))
	result.Summary = r.String(result.Summary)
	result.CollectionMethod = r.String(result.CollectionMethod)
	for i := range result.Findings {
		result.Findings[i].Code = r.String(result.Findings[i].Code)
		result.Findings[i].Title = r.String(result.Findings[i].Title)
		result.Findings[i].Detail = r.String(result.Findings[i].Detail)
		if context := result.Findings[i].Context; context != nil {
			safeContext := *context
			safeContext.Actual = r.findingContextValue(safeContext.Actual)
			safeContext.Threshold = r.findingContextValue(safeContext.Threshold)
			safeContext.Unit = r.String(safeContext.Unit)
			safeContext.Comparison = r.String(safeContext.Comparison)
			result.Findings[i].Context = &safeContext
		}
	}
	for i := range result.Measurements {
		result.Measurements[i].Name = r.String(result.Measurements[i].Name)
		result.Measurements[i].Unit = r.String(result.Measurements[i].Unit)
		result.Measurements[i].Value = r.Value(result.Measurements[i].Value)
	}
	for i := range result.Evidence {
		result.Evidence[i].Label = r.String(result.Evidence[i].Label)
		result.Evidence[i].Value = r.String(result.Evidence[i].Value)
	}
	return result.Safe()
}

func (r Redactor) findingContextValue(value any) any {
	switch typed := value.(type) {
	case string:
		return r.String(typed)
	case nil, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return typed
	default:
		return r.Value(typed)
	}
}

func (r Redactor) SafeSnapshot(snapshot domain.RunSnapshot) domain.RunSnapshot {
	result := snapshot
	result.Run.ID = r.String(result.Run.ID)
	result.Run.TargetIDs = append([]string(nil), result.Run.TargetIDs...)
	for i := range result.Run.TargetIDs {
		result.Run.TargetIDs[i] = r.String(result.Run.TargetIDs[i])
	}
	result.Targets = append([]domain.Target(nil), snapshot.Targets...)
	for i := range result.Targets {
		result.Targets[i] = r.SafeTarget(result.Targets[i])
	}
	result.Results = append([]domain.Result(nil), snapshot.Results...)
	for i := range result.Results {
		result.Results[i].Findings = append([]domain.Finding(nil), snapshot.Results[i].Findings...)
		result.Results[i].Measurements = append([]domain.Measurement(nil), snapshot.Results[i].Measurements...)
		result.Results[i].Evidence = append([]domain.Evidence(nil), snapshot.Results[i].Evidence...)
		result.Results[i] = r.SafeResult(result.Results[i])
	}
	return result
}

// ValidateProcessArguments rejects secret-bearing command-line flags. Worker
// arguments should contain IDs and policy selectors only; credentials travel
// through a protected adapter, never through argv.
func ValidateProcessArguments(arguments []string) error {
	for _, argument := range arguments {
		trimmed := strings.TrimSpace(argument)
		if strings.ContainsAny(trimmed, "\r\n") {
			return errors.New("process argument contains a control character")
		}
		flag := strings.TrimLeft(trimmed, "-")
		if processSecretArg.MatchString(flag) {
			return errors.New("process argument may contain authentication material")
		}
		if assignmentSecret.MatchString(trimmed) || bearerSecret.MatchString(trimmed) {
			return errors.New("process arguments must not contain credential-bearing text")
		}
	}
	return nil
}

func ContainsMarker(value any, markers ...string) bool {
	encoded, err := json.Marshal(value)
	if err != nil {
		return false
	}
	text := string(encoded)
	for _, marker := range markers {
		if marker != "" && strings.Contains(text, marker) {
			return true
		}
	}
	return false
}
