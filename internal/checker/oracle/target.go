package oracle

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math"
	"net"
	"regexp"
	"strings"
	"time"
)

var identifierPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_$#.-]{0,127}$`)
var hostnameLabelPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func ValidateTarget(target Target) []ValidationError {
	var validation []ValidationError
	add := func(field, code, message string) {
		validation = append(validation, ValidationError{Field: field, Code: code, Message: message})
	}

	if strings.TrimSpace(target.ID) == "" {
		add("id", "required", "target ID is required")
	}
	if strings.TrimSpace(target.Name) == "" {
		add("name", "required", "target name is required")
	}
	if !validHost(target.Host) {
		add("host", "invalid", "host must be a hostname or IP address without credentials or a port")
	}
	if target.Port < 1 || target.Port > 65535 {
		add("port", "range", "port must be between 1 and 65535")
	}
	if target.ServiceName == "" && target.SID == "" {
		add("serviceName", "required", "service name or SID is required")
	}
	if target.ServiceName != "" && !identifierPattern.MatchString(target.ServiceName) {
		add("serviceName", "invalid", "service name contains unsupported characters")
	}
	if target.SID != "" && !identifierPattern.MatchString(target.SID) {
		add("sid", "invalid", "SID contains unsupported characters")
	}
	if strings.TrimSpace(target.CredentialProfileID) == "" {
		add("credentialProfileId", "required", "database credential profile is required")
	}
	if target.Timeout <= 0 || target.Timeout > 24*time.Hour {
		add("timeout", "range", "timeout must be greater than zero and no longer than 24 hours")
	}

	thresholds := target.Thresholds.withDefaults()
	validateThresholdPair := func(warningField, criticalField string, warning, critical float64) {
		if math.IsNaN(warning) || math.IsInf(warning, 0) || warning <= 0 || warning > 100 {
			add(warningField, "range", "warning threshold must be greater than 0 and at most 100")
		}
		if math.IsNaN(critical) || math.IsInf(critical, 0) || critical <= 0 || critical > 100 {
			add(criticalField, "range", "critical threshold must be greater than 0 and at most 100")
		}
		if warning > 0 && critical > 0 && warning >= critical {
			add(criticalField, "ordering", "critical threshold must be higher than warning threshold")
		}
	}
	validateThresholdPair("thresholds.tablespaceWarningPercent", "thresholds.tablespaceCriticalPercent", thresholds.TablespaceWarningPercent, thresholds.TablespaceCriticalPercent)
	validateThresholdPair("thresholds.fraWarningPercent", "thresholds.fraCriticalPercent", thresholds.FRAWarningPercent, thresholds.FRACriticalPercent)
	validateThresholdPair("thresholds.filesystemWarningPercent", "thresholds.filesystemCriticalPercent", thresholds.FilesystemWarningPercent, thresholds.FilesystemCriticalPercent)
	if thresholds.PasswordWarningDays < 0 || thresholds.PasswordWarningDays > 3650 {
		add("thresholds.passwordWarningDays", "range", "password warning days must be between 0 and 3650")
	}

	filesystems := target.allFilesystems()
	if len(filesystems) > 0 && target.SSH == nil {
		add("ssh", "required", "SSH configuration is required when filesystem checks are configured")
	}
	for index, filesystem := range filesystems {
		field := fmt.Sprintf("filesystems[%d]", index)
		if !validAbsolutePath(filesystem.Path) {
			add(field+".path", "invalid", "filesystem path must be absolute and contain no parent traversal")
		}
		if filesystem.CapacityGB <= 0 {
			add(field+".capacityGB", "range", "configured filesystem capacity must be greater than zero")
		}
		if filesystem.WarningPercent != 0 || filesystem.CriticalPercent != 0 {
			validateThresholdPair(field+".warningPercent", field+".criticalPercent", filesystem.WarningPercent, filesystem.CriticalPercent)
		}
	}

	if target.SSH != nil {
		ssh := target.SSH
		if !validHost(ssh.Host) {
			add("ssh.host", "invalid", "SSH host must be a hostname or IP address")
		}
		if ssh.Port < 1 || ssh.Port > 65535 {
			add("ssh.port", "range", "SSH port must be between 1 and 65535")
		}
		if strings.TrimSpace(ssh.CredentialProfileID) == "" {
			add("ssh.credentialProfileId", "required", "SSH credential profile is required")
		}
		if err := ValidatePinnedFingerprint(ssh.PinnedFingerprint); err != nil {
			add("ssh.pinnedFingerprint", "invalid", "a pinned SSH fingerprint is required")
		}
	}

	return validation
}

func (t Target) Validate() []ValidationError { return ValidateTarget(t) }

func validHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" || len(host) > 253 || strings.ContainsAny(host, "\r\n/@\\ ") {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	if strings.HasSuffix(host, ".") {
		host = strings.TrimSuffix(host, ".")
	}
	labels := strings.Split(host, ".")
	if len(labels) == 0 {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || !hostnameLabelPattern.MatchString(label) || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
	}
	return true
}

func validAbsolutePath(path string) bool {
	path = strings.TrimSpace(path)
	if path == "" || strings.ContainsAny(path, "\r\n\"';&|$`") {
		return false
	}
	if !strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "\\") && !(len(path) >= 3 && path[1] == ':' && (path[2] == '\\' || path[2] == '/')) {
		return false
	}
	for _, part := range strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return false
		}
	}
	return true
}

func ValidatePinnedFingerprint(fingerprint string) error {
	fingerprint = strings.TrimSpace(fingerprint)
	if fingerprint == "" {
		return fmt.Errorf("fingerprint is required")
	}
	if prefix, encoded, ok := strings.Cut(fingerprint, ":"); ok && strings.EqualFold(prefix, "SHA256") {
		decoded, err := base64.RawStdEncoding.DecodeString(encoded)
		if err != nil {
			decoded, err = base64.StdEncoding.DecodeString(encoded)
		}
		if err != nil || len(decoded) != 32 {
			return fmt.Errorf("SHA256 fingerprint must contain a 32-byte base64 digest")
		}
		return nil
	}
	if len(fingerprint) != 47 && len(fingerprint) != 59 && len(fingerprint) != 95 && len(fingerprint) != 98 {
		return fmt.Errorf("hex fingerprint must contain 16, 20, 32, or 33 colon-separated bytes")
	}
	parts := strings.Split(fingerprint, ":")
	if len(parts) != 16 && len(parts) != 20 && len(parts) != 32 && len(parts) != 33 {
		return fmt.Errorf("hex fingerprint must contain 16, 20, 32, or 33 colon-separated bytes")
	}
	for _, part := range parts {
		if len(part) != 2 {
			return fmt.Errorf("hex fingerprint contains an invalid byte")
		}
		if _, err := hex.DecodeString(part); err != nil {
			return fmt.Errorf("hex fingerprint contains an invalid byte")
		}
	}
	return nil
}

func targetSummary(target Target) TargetSummary {
	summary := TargetSummary{
		ID:          sanitizeText(target.ID),
		Name:        sanitizeText(target.Name),
		Host:        sanitizeText(target.Host),
		Port:        target.Port,
		ServiceName: sanitizeText(target.ServiceName),
		SID:         sanitizeText(target.SID),
	}
	if target.SSH != nil {
		summary.SSHHost = sanitizeText(target.SSH.Host)
		summary.SSHPort = target.SSH.Port
	}
	return summary
}
