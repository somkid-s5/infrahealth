package activedirectory

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

var (
	secretAssignment = regexp.MustCompile(`(?i)\b(password|passwd|pwd|token|secret|api[_ -]?key|authorization|cookie|private[_ -]?key)\b\s*[:=]\s*[^\s,;]+`)
	bearerValue      = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]+`)
	credentialQuery  = regexp.MustCompile(`(?i)([?&](?:password|passwd|pwd|token|secret|api[_-]?key)=[^&#\s]*)`)
)

// RedactText removes common credential-bearing fragments before text can be
// copied into a Finding, log, report, or frontend payload.
func RedactText(value string) string {
	value = secretAssignment.ReplaceAllString(value, `$1=[REDACTED]`)
	value = bearerValue.ReplaceAllString(value, `$1 [REDACTED]`)
	value = credentialQuery.ReplaceAllString(value, `$1=[REDACTED]`)
	return value
}

// SafeText removes control characters, folds whitespace, redacts secrets, and
// applies a deterministic rune limit. It is intentionally suitable for UI
// display and persisted evidence, not for diagnostics that require raw output.
func SafeText(value string, limit int) string {
	if limit <= 0 {
		limit = DefaultMaxEvidence
	}
	value = RedactText(value)
	var builder strings.Builder
	lastSpace := false
	for _, runeValue := range value {
		if unicode.IsControl(runeValue) || unicode.IsSpace(runeValue) {
			if builder.Len() > 0 {
				lastSpace = true
			}
			continue
		}
		if lastSpace {
			builder.WriteByte(' ')
			lastSpace = false
		}
		builder.WriteRune(runeValue)
	}
	result := strings.TrimSpace(builder.String())
	runes := []rune(result)
	if len(runes) > limit {
		result = string(runes[:limit]) + "…"
	}
	return result
}

// SanitizeEvidence recursively converts untrusted parser values to a bounded,
// display-safe shape. Maps are sorted by SafeEvidenceMap for deterministic
// report rendering.
func SanitizeEvidence(value any, limit int) any {
	switch typed := value.(type) {
	case string:
		return SafeText(typed, limit)
	case []string:
		result := make([]any, len(typed))
		for index, item := range typed {
			result[index] = SafeText(item, limit)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			result[index] = SanitizeEvidence(item, limit)
		}
		return result
	case map[string]string:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			result[SafeText(key, limit)] = SafeText(item, limit)
		}
		return result
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			result[SafeText(key, limit)] = SanitizeEvidence(item, limit)
		}
		return result
	default:
		return value
	}
}

func SafeEvidenceMap(values map[string]string, limit int) []Evidence {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]Evidence, 0, len(keys))
	for _, key := range keys {
		result = append(result, Evidence{Label: SafeText(key, limit), Value: SafeText(values[key], limit)})
	}
	return result
}

func safeDiagnostic(stage, code, message string, recoverable bool) Diagnostic {
	return Diagnostic{
		Stage:       SafeText(stage, 64),
		Code:        SafeText(code, 64),
		Message:     SafeText(message, DefaultMaxEvidence),
		Recoverable: recoverable,
	}
}

func safeFinding(code, title, detail string, severity Status) Finding {
	if !severity.Valid() {
		severity = StatusUnknown
	}
	return Finding{
		Code:     SafeText(code, 64),
		Title:    SafeText(title, 120),
		Detail:   SafeText(detail, DefaultMaxEvidence),
		Severity: severity,
	}
}

func safeErrorCode(value string) string {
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

func displayStatus(status Status) string {
	if !status.Valid() {
		return string(StatusUnknown)
	}
	return string(status)
}

func statusMessage(status Status) string {
	switch status {
	case StatusOK:
		return "Available"
	case StatusWarning:
		return "Outside the warning threshold"
	case StatusCritical:
		return "Required evidence failed"
	default:
		return "Evidence is unavailable"
	}
}

func formatAge(age *float64) string {
	if age == nil {
		return "unknown"
	}
	return fmt.Sprintf("%.1f min", *age)
}
