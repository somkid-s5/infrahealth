package oracle

import (
	"regexp"
	"strings"
	"unicode"
)

var sensitiveAssignment = regexp.MustCompile(`(?i)(password|passwd|pwd|secret|token|authorization|private[_ -]?key)(\s*[:=]\s*)([^\s,;]+)`)
var sensitiveUserInfo = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)?[^\s/@:]+:[^\s/@]+@`)

// sanitizeText is used on every string that crosses the checker result
// boundary. It strips control characters and removes common secret-shaped
// assignments from adapter-provided values without ever returning raw driver
// error text as a diagnostic.
func sanitizeText(value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' {
			return ' '
		}
		return r
	}, value)
	value = sensitiveAssignment.ReplaceAllString(value, "$1$2[redacted]")
	value = sensitiveUserInfo.ReplaceAllString(value, "[redacted]@")
	return strings.TrimSpace(value)
}

func diagnosticFor(stage string, err error, recoverable bool) Diagnostic {
	kind := kindOf(err)
	message := map[ErrorKind]string{
		ErrorAuthentication: "authentication failed; no database values were retained",
		ErrorPrivilege:      "the credential lacks privilege for this read-only probe",
		ErrorTimeout:        "the read-only probe timed out",
		ErrorFingerprint:    "SSH host fingerprint did not match the pinned fingerprint",
		ErrorListener:       "Oracle listener is unreachable",
		ErrorUnavailable:    "the read-only endpoint is unavailable",
		ErrorParse:          "the read-only response could not be parsed",
		ErrorCancelled:      "the probe was cancelled",
		ErrorUnknown:        "the read-only probe failed",
	}[kind]
	if message == "" {
		message = "the read-only probe failed"
	}
	return Diagnostic{Stage: sanitizeText(stage), Code: string(kind), Message: message, Recoverable: recoverable}
}
