package memory

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	secretAssignmentPattern = regexp.MustCompile(`(?i)(\b(?:password|passwd|pwd|passphrase|token|secret|api[_ -]?key|authorization|cookie|private[_ -]?key)\b\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;]+)`)
	bearerPattern           = regexp.MustCompile(`(?i)(\bBearer\s+)[A-Za-z0-9._~+/=-]+`)
	privateKeyPattern       = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
	powershellErrorPattern  = regexp.MustCompile(`(?s)<S\s+S="Error">(.*?)</S>`)
)

const redactionReplacement = "***"

// RedactText is deliberately applied to every display-facing error and free
// text field. Exact values supplied by the credential adapter are replaced
// before the generic assignment patterns are applied.
func RedactText(value string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			value = strings.ReplaceAll(value, secret, redactionReplacement)
		}
	}
	value = privateKeyPattern.ReplaceAllString(value, redactionReplacement)
	value = secretAssignmentPattern.ReplaceAllString(value, `${1}`+redactionReplacement)
	value = bearerPattern.ReplaceAllString(value, `${1}`+redactionReplacement)
	return value
}

func isSensitiveField(name string) bool {
	normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(name))
	for _, marker := range []string{
		"password", "passwd", "pwd", "passphrase", "token", "secret", "authorization",
		"cookie", "privatekey", "apikey", "accesskey", "clientsecret", "credentialvalue",
	} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

// RedactValue recursively protects JSON-like evidence. It is intentionally
// conservative around keys while preserving harmless diagnostic structure.
func RedactValue(value any, secrets ...string) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, child := range typed {
			if isSensitiveField(key) {
				result[key] = redactionReplacement
				continue
			}
			result[key] = RedactValue(child, secrets...)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for index, child := range typed {
			result[index] = RedactValue(child, secrets...)
		}
		return result
	case []string:
		result := make([]string, len(typed))
		for index, child := range typed {
			result[index] = RedactText(child, secrets...)
		}
		return result
	case string:
		return RedactText(typed, secrets...)
	case []byte:
		return redactionReplacement
	default:
		return value
	}
}

func sanitizeEvidence(value map[string]any, secrets ...string) map[string]any {
	if len(value) == 0 {
		return nil
	}
	clean, ok := RedactValue(value, secrets...).(map[string]any)
	if !ok {
		return nil
	}
	return clean
}

// BoundedOutput retains at most limit bytes and marks truncation in a way
// that remains valid UTF-8. The limit is applied before persistence or parse.
func BoundedOutput(value string, limit int) (output string, truncated bool) {
	if limit <= 0 {
		limit = DefaultMaxOutputBytes
	}
	if len(value) <= limit {
		return value, false
	}
	suffix := "...[truncated]"
	if limit <= len(suffix) {
		return suffix[:limit], true
	}
	cut := limit - len(suffix)
	for cut > 0 && !utf8.ValidString(value[:cut]) {
		cut--
	}
	return value[:cut] + suffix, true
}

type boundedBuffer struct {
	bytes.Buffer
	limit     int
	truncated bool
}

func newBoundedBuffer(limit int) *boundedBuffer {
	if limit <= 0 {
		limit = DefaultMaxOutputBytes
	}
	return &boundedBuffer{limit: limit}
}

func (b *boundedBuffer) Write(value []byte) (int, error) {
	remaining := b.limit - b.Len()
	if remaining <= 0 {
		b.truncated = true
		// Returning len(value) avoids making a child process fail merely because
		// its diagnostic stream was noisy; the caller still receives Truncated.
		return len(value), nil
	}
	if len(value) > remaining {
		_, _ = b.Buffer.Write(value[:remaining])
		b.truncated = true
		return len(value), nil
	}
	return b.Buffer.Write(value)
}

func (b *boundedBuffer) Value() (string, bool) {
	return BoundedOutput(b.String(), b.limit)
}

func safeError(err error, secrets ...string) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(RedactText(err.Error(), secrets...))
	if message == "" {
		message = "collection failed"
	}
	bounded, _ := BoundedOutput(message, DefaultMaxOutputBytes)
	return bounded
}

func processMessage(process ProcessResult) string {
	message := strings.TrimSpace(process.Stderr)
	if message == "" {
		message = strings.TrimSpace(process.Stdout)
	}
	if message == "" {
		message = "native command returned no evidence"
	}
	if strings.Contains(message, "#< CLIXML") {
		matches := powershellErrorPattern.FindAllStringSubmatch(message, -1)
		if len(matches) > 0 {
			parts := make([]string, 0, len(matches))
			for _, match := range matches {
				if len(match) < 2 {
					continue
				}
				part := html.UnescapeString(match[1])
				part = strings.ReplaceAll(part, "_x000D__x000A_", " ")
				part = strings.ReplaceAll(part, "_x000A_", " ")
				part = strings.ReplaceAll(part, "_x000D_", " ")
				if part = strings.Join(strings.Fields(part), " "); part != "" {
					parts = append(parts, part)
				}
			}
			if len(parts) > 0 {
				message = strings.Join(parts, " | ")
			}
		}
	}
	message = strings.Join(strings.Fields(message), " ")
	return ensureBounded(message, 2048)
}

func operationContext(parent context.Context, timeout int64) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	duration := DefaultTimeout
	if timeout > 0 {
		duration = timeFromMillis(timeout)
	}
	return context.WithTimeout(parent, duration)
}

func timeFromMillis(value int64) time.Duration {
	if value <= 0 {
		return DefaultTimeout
	}
	return time.Duration(value) * time.Millisecond
}

func classifyContextError(ctx context.Context, err error) ErrorCode {
	if errors.Is(err, context.Canceled) || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) {
		return ErrorCodeCancelled
	}
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return ErrorCodeTimeout
	}
	return ""
}

func unknownSummary(code ErrorCode) string {
	switch code {
	case ErrorCodeCancelled:
		return "Cancelled by operator"
	case ErrorCodeTimeout:
		return "Connection timed out"
	case ErrorCodeFingerprintRequired:
		return "SSH host fingerprint requires first-use confirmation"
	case ErrorCodeFingerprintChanged:
		return "SSH host fingerprint changed; connection blocked"
	case ErrorCodeOutputLimit:
		return "Remote command output exceeded the safety limit"
	default:
		return "Memory evidence could not be collected"
	}
}

func ensureBounded(value string, limit int, secrets ...string) string {
	value, _ = BoundedOutput(value, limit)
	return RedactText(value, secrets...)
}

func validateNoSecretText(value string, secrets ...string) error {
	clean := RedactText(value, secrets...)
	if strings.Contains(clean, redactionReplacement) && len(secrets) > 0 {
		return fmt.Errorf("value contains credential material")
	}
	return nil
}

var _ io.Writer = (*boundedBuffer)(nil)
