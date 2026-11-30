package domain

import (
	"encoding/json"
	"net/url"
	"strings"
)

func ValidateTarget(target Target) []ValidationError {
	errs := make([]ValidationError, 0, 4)
	if target.CheckerKey == CheckerHardware && strings.TrimSpace(target.Configuration["unusedPortIds"]) != "" {
		var ids []string
		err := json.Unmarshal([]byte(target.Configuration["unusedPortIds"]), &ids)
		valid := err == nil && ids != nil && len(ids) <= 4096
		for _, id := range ids {
			if strings.TrimSpace(id) == "" || len(id) > 2048 || strings.ContainsAny(id, "\r\n\x00") {
				valid = false
			}
		}
		if !valid {
			errs = append(errs, ValidationError{Field: "configuration.unusedPortIds", Code: "invalid", Message: "Unused ports must be a JSON array of non-empty stable port IDs"})
		}
	}
	if strings.TrimSpace(target.Name) == "" {
		errs = append(errs, ValidationError{Field: "name", Code: "required", Message: "Target name is required"})
	}
	if !target.CheckerKey.Valid() {
		errs = append(errs, ValidationError{Field: "checkerKey", Code: "unsupported", Message: "Select a supported Health Checker"})
	}
	if strings.TrimSpace(target.Endpoint) == "" {
		errs = append(errs, ValidationError{Field: "endpoint", Code: "required", Message: "Endpoint is required"})
	} else if strings.Contains(target.Endpoint, " ") {
		errs = append(errs, ValidationError{Field: "endpoint", Code: "invalid", Message: "Endpoint must not contain spaces"})
	} else if strings.Contains(target.Endpoint, "://") {
		parsed, err := url.Parse(target.Endpoint)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			errs = append(errs, ValidationError{Field: "endpoint", Code: "invalid", Message: "Endpoint must be a valid host or URL"})
		} else if parsed.User != nil {
			errs = append(errs, ValidationError{Field: "endpoint", Code: "secret_not_allowed", Message: "Credentials must be stored in a Credential Profile"})
		}
	}
	if target.Transport.AllowInsecureHTTP && !strings.HasPrefix(strings.ToLower(target.Endpoint), "http://") {
		errs = append(errs, ValidationError{Field: "transport.allowInsecureHTTP", Code: "incompatible", Message: "Allow insecure HTTP is only valid for an HTTP endpoint"})
	}
	if target.Transport.AllowInsecureTLS {
		// This is intentionally accepted, but callers should render the persistent
		// risk marker. VerifyTLS remains the secure default for new Targets.
	}
	if target.Transport.AcceptUnknownSSHHostKeys {
		configuration := target.Configuration
		platform := strings.ToLower(strings.TrimSpace(configuration["platform"]))
		protocol := strings.ToLower(strings.TrimSpace(configuration["protocol"]))
		if target.CheckerKey != CheckerHardware || (platform != "fabric-os" && platform != "fabric") || protocol != "ssh" {
			errs = append(errs, ValidationError{Field: "transport.acceptUnknownSSHHostKeys", Code: "incompatible", Message: "Accepting unknown SSH host keys is only valid for Fabric OS SSH Targets"})
		} else if strings.TrimSpace(configuration["transportWarning"]) == "" {
			errs = append(errs, ValidationError{Field: "configuration.transportWarning", Code: "required", Message: "A visible warning is required when accepting unknown SSH host keys"})
		}
	}
	return errs
}

// RetiredWebLogic reports targets retained solely for historical records.
func RetiredWebLogic(target Target) bool {
	if target.CheckerKey != CheckerServiceChecks {
		return false
	}
	for _, key := range []string{"component", "componentType", "kind", "type"} {
		value := strings.ToLower(strings.TrimSpace(target.Configuration[key]))
		if value != "" {
			return value == "weblogic" || value == "weblogic-runtime"
		}
	}
	return false
}
