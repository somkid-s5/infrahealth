// Package redact contains the last-line safety barrier used before values
// enter SQLite, worker diagnostics, logs, reports, or UI payloads.
package redact

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const Replacement = "[REDACTED]"

var (
	sensitiveKeyReplacer = strings.NewReplacer("_", "", "-", "", " ", "")
	authorizationPattern = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*)(?:[^\s,;]+\s+)?[^\s,;]+`)
	cookiePattern        = regexp.MustCompile(`(?i)((?:cookie|set-cookie)\s*[:=]\s*)([^\r\n]+)`)
	querySecretPattern   = regexp.MustCompile(`(?i)([?&](?:token|secret|password|api[_-]?key|access[_-]?token)=)[^&\s]+`)
	urlPasswordPattern   = regexp.MustCompile(`(?i)(://[^/@:\s]+:)[^@/\s]+@`)
)

// IsSensitiveKey intentionally excludes safe references such as
// credentialProfileID. A key is sensitive only when it names secret material,
// not merely a relationship to a Credential Profile.
func IsSensitiveKey(key string) bool {
	normalized := strings.ToLower(sensitiveKeyReplacer.Replace(key))
	for _, term := range []string{
		"password", "passwd", "passphrase", "secret", "token", "authorization",
		"cookie", "privatekey", "privatekeypem", "apikey", "accesskey", "clientsecret",
		"credentialvalue", "credentialdata",
	} {
		if strings.Contains(normalized, term) {
			return true
		}
	}
	return false
}

// HasSensitiveKey reports whether an arbitrary JSON-like value contains a
// field whose name cannot safely be persisted.
func HasSensitiveKey(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if IsSensitiveKey(key) || HasSensitiveKey(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if HasSensitiveKey(child) {
				return true
			}
		}
	}
	return false
}

// ValidateSafeJSON rejects secret-bearing fields rather than silently storing
// a damaged Target configuration. Persistence still calls RedactJSON as a
// defense in depth for values arriving through older callers.
func ValidateSafeJSON(data []byte) error {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return fmt.Errorf("decode value: %w", err)
	}
	if HasSensitiveKey(value) {
		return errors.New("secret-bearing fields are not accepted in persisted configuration")
	}
	return nil
}

// Redact walks a JSON-compatible value and replaces secret-bearing fields.
func Redact(value any) any {
	return redactValue(value, true)
}

func redactValue(value any, copyValue bool) any {
	switch typed := value.(type) {
	case map[string]any:
		result := typed
		if copyValue {
			result = make(map[string]any, len(typed))
		}
		for key, child := range typed {
			if IsSensitiveKey(key) {
				result[key] = Replacement
				continue
			}
			result[key] = redactValue(child, copyValue)
		}
		return result
	case []any:
		result := typed
		if copyValue {
			result = make([]any, len(typed))
		}
		for i, child := range typed {
			result[i] = redactValue(child, copyValue)
		}
		return result
	case string:
		return RedactString(typed)
	default:
		return value
	}
}

func RedactJSON(data []byte) ([]byte, error) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode JSON for redaction: %w", err)
	}
	return json.Marshal(redactValue(value, false))
}

// ValidateAndRedactJSON rejects sensitive keys before redacting transport text.
func ValidateAndRedactJSON(data []byte) ([]byte, bool, error) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, false, fmt.Errorf("decode JSON for redaction: %w", err)
	}
	if HasSensitiveKey(value) {
		return nil, true, nil
	}
	result, err := json.Marshal(redactValue(value, false))
	return result, false, err
}

// RedactString removes common credential-bearing transport text and exact
// secret markers supplied by a caller. It does not attempt to infer ordinary
// endpoint names or usernames as secrets.
func RedactString(value string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			value = strings.ReplaceAll(value, secret, Replacement)
		}
	}
	if strings.ContainsAny(value, ":=") {
		// Each precheck uses a literal required by the corresponding pattern.
		lower := strings.ToLower(value)
		if strings.Contains(lower, "authorization") {
			value = authorizationPattern.ReplaceAllString(value, `${1}`+Replacement)
		}
		if strings.Contains(lower, "cookie") {
			value = cookiePattern.ReplaceAllString(value, `${1}`+Replacement)
		}
	}
	if strings.Contains(value, "=") && strings.ContainsAny(value, "?&") {
		value = querySecretPattern.ReplaceAllString(value, `${1}`+Replacement)
	}
	if strings.Contains(value, "://") && strings.Contains(value, "@") {
		value = urlPasswordPattern.ReplaceAllString(value, `${1}`+Replacement+"@")
	}
	return value
}

func SafeError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	return errors.New(RedactString(err.Error(), secrets...))
}
