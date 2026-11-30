package servicechecks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

type WebLogicConfig struct {
	ID                  string          `json:"id"`
	Name                string          `json:"name"`
	Endpoint            string          `json:"endpoint"`
	RuntimeName         string          `json:"runtimeName"`
	CredentialProfileID string          `json:"credentialProfileId"`
	Timeout             time.Duration   `json:"timeout"`
	Transport           TransportPolicy `json:"transport"`
}

type WebLogicTarget = WebLogicConfig

type WebLogicChecker struct {
	HTTP        HTTPGetter
	Credentials CredentialProvider
	Clock       Clock
}

func ValidateWebLogicConfig(config WebLogicConfig) []ValidationError {
	errorsFound := make([]ValidationError, 0, 6)
	if strings.TrimSpace(config.ID) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "id", Code: "required", Message: "Target id is required"})
	}
	if strings.TrimSpace(config.Name) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "name", Code: "required", Message: "Target name is required"})
	}
	if strings.TrimSpace(config.Endpoint) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "endpoint", Code: "required", Message: "Management endpoint is required"})
	} else if err := validateEndpointPolicy(config.Endpoint, config.Transport); err != nil {
		errorsFound = append(errorsFound, ValidationError{Field: "endpoint", Code: "invalid_transport", Message: err.Error()})
	}
	if strings.TrimSpace(config.RuntimeName) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "runtimeName", Code: "required", Message: "Runtime name is required"})
	}
	if strings.TrimSpace(config.CredentialProfileID) == "" {
		errorsFound = append(errorsFound, ValidationError{Field: "credentialProfileId", Code: "required", Message: "Credential Profile reference is required"})
	}
	if config.Timeout < 0 {
		errorsFound = append(errorsFound, ValidationError{Field: "timeout", Code: "invalid", Message: "Timeout cannot be negative"})
	}
	return errorsFound
}

func (c WebLogicChecker) TestConnection(ctx context.Context, config WebLogicConfig) ConnectionResult {
	checkedAt := nowUTC(c.Clock)
	risk := config.Transport.RiskFor(config.Endpoint)
	if validation := ValidateWebLogicConfig(config); len(validation) != 0 {
		return ConnectionResult{Status: StatusUnknown, Summary: "WebLogic Target configuration is invalid", CapabilityCode: "invalid_configuration", CollectionMethod: "read-only HTTP GET", CheckedAt: checkedAt, TransportRisk: risk}
	}
	if c.HTTP == nil {
		return ConnectionResult{Status: StatusUnknown, Summary: "WebLogic HTTP capability is unavailable", CapabilityCode: "capability_unavailable", CollectionMethod: "read-only HTTP GET", CheckedAt: checkedAt, TransportRisk: risk}
	}
	endpoint, err := webLogicEndpoint(config.Endpoint)
	if err != nil {
		return ConnectionResult{Status: StatusUnknown, Summary: "WebLogic endpoint is invalid", CapabilityCode: "invalid_endpoint", CollectionMethod: "read-only HTTP GET", CheckedAt: checkedAt, TransportRisk: risk}
	}
	operationContext, cancel := targetContext(ctx, config.Timeout)
	defer cancel()
	response, requestErr := c.HTTP.Get(operationContext, HTTPRequest{URL: endpoint, CredentialRef: config.CredentialProfileID})
	if requestErr != nil {
		code, summary := displaySafeFailure("connection_failed", requestErr)
		if requestDeadlineError(operationContext, requestErr) {
			code, summary = "timeout", timeoutSummary()
		}
		return ConnectionResult{Status: StatusUnknown, Summary: summary, CapabilityCode: code, CollectionMethod: "read-only HTTP GET", CheckedAt: checkedAt, TransportRisk: risk}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return ConnectionResult{Status: StatusUnknown, Summary: statusSummary(response.StatusCode), CapabilityCode: httpStatusCode(response.StatusCode), CollectionMethod: "read-only HTTP GET", CheckedAt: checkedAt, TransportRisk: risk}
	}
	if _, err := parseWebLogicRuntimes(response.Body); err != nil {
		return ConnectionResult{Status: StatusUnknown, Summary: "WebLogic endpoint returned an unreadable response", CapabilityCode: "malformed_response", CollectionMethod: "read-only HTTP GET", CheckedAt: checkedAt, TransportRisk: risk}
	}
	return ConnectionResult{Status: StatusOK, Summary: "WebLogic management endpoint is reachable", CapabilityCode: "", CollectionMethod: "read-only HTTP GET", CheckedAt: checkedAt, TransportRisk: risk}
}

func (c WebLogicChecker) Run(ctx context.Context, config WebLogicConfig) ComponentResult {
	started := nowUTC(c.Clock)
	result := newComponentResult("weblogic-runtime", config.ID, config.Name, config.Endpoint, started)
	result.TransportRisk = config.Transport.RiskFor(config.Endpoint)
	if validation := ValidateWebLogicConfig(config); len(validation) != 0 {
		result.Partial = true
		result.ErrorCode = "invalid_configuration"
		result.Findings = []Finding{{Code: "invalid_configuration", Title: "Configuration is incomplete", Detail: "The WebLogic Target configuration is invalid", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "WebLogic runtime evidence is unavailable", nowUTC(c.Clock))
	}
	if c.HTTP == nil {
		result.Partial = true
		result.ErrorCode = "capability_unavailable"
		result.Findings = []Finding{{Code: "capability_unavailable", Title: "HTTP capability unavailable", Detail: "The read-only HTTP adapter is not configured", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "WebLogic runtime evidence is unavailable", nowUTC(c.Clock))
	}
	endpoint, err := webLogicEndpoint(config.Endpoint)
	if err != nil {
		result.Partial = true
		result.ErrorCode = "invalid_endpoint"
		result.Findings = []Finding{{Code: "invalid_endpoint", Title: "Endpoint is invalid", Detail: "The WebLogic management endpoint is not a supported HTTP URL", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "WebLogic runtime evidence is unavailable", nowUTC(c.Clock))
	}
	operationContext, cancel := targetContext(ctx, config.Timeout)
	defer cancel()
	response, requestErr := c.HTTP.Get(operationContext, HTTPRequest{URL: endpoint, CredentialRef: config.CredentialProfileID})
	if requestErr != nil {
		code, summary := displaySafeFailure("collection_failed", requestErr)
		if requestDeadlineError(operationContext, requestErr) {
			code, summary = "timeout", timeoutSummary()
		}
		result.Partial = true
		result.ErrorCode = code
		result.Findings = []Finding{{Code: code, Title: "WebLogic evidence unavailable", Detail: summary, Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, summary, nowUTC(c.Clock))
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		code := httpStatusCode(response.StatusCode)
		result.Partial = true
		result.ErrorCode = code
		result.Findings = []Finding{{Code: code, Title: "WebLogic endpoint request failed", Detail: statusSummary(response.StatusCode), Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "WebLogic runtime evidence is unavailable", nowUTC(c.Clock))
	}
	runtimes, parseErr := parseWebLogicRuntimes(response.Body)
	if parseErr != nil {
		result.Partial = true
		result.ErrorCode = "malformed_response"
		result.Findings = []Finding{{Code: "malformed_response", Title: "WebLogic response is malformed", Detail: "The management response did not contain parseable runtime data", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "WebLogic runtime evidence is unavailable", nowUTC(c.Clock))
	}
	var runtime *webLogicRuntime
	for index := range runtimes {
		if strings.EqualFold(runtimes[index].Name, config.RuntimeName) {
			runtime = &runtimes[index]
			break
		}
	}
	if runtime == nil {
		result.Partial = true
		result.ErrorCode = "runtime_not_found"
		result.Findings = []Finding{{Code: "runtime_not_found", Title: "Runtime was not found", Detail: "The configured WebLogic runtime was not present in the read-only response", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, "Configured WebLogic runtime was not found", nowUTC(c.Clock))
	}
	result.Measurements["runtime"] = runtime.Name
	result.Measurements["state"] = runtime.State
	result.Measurements["health"] = runtime.Health
	result.Evidence = append(result.Evidence,
		Evidence{Label: "Runtime", Value: runtime.Name},
		Evidence{Label: "State", Value: runtime.State},
		Evidence{Label: "Health", Value: runtime.Health},
	)
	state := normalizeToken(runtime.State)
	health := normalizeHealth(runtime.Health)
	switch {
	case state == "RUNNING" && health == "OK":
		return finishComponentResult(result, StatusOK, fmt.Sprintf("%s: RUNNING / HEALTH_OK", runtime.Name), nowUTC(c.Clock))
	case health == "CRITICAL" || state == "FAILED" || state == "UNKNOWN":
		result.Findings = []Finding{{Code: "runtime_unhealthy", Title: "WebLogic runtime is unhealthy", Detail: "The runtime is not in the required RUNNING and HEALTH_OK state", Severity: StatusCritical}}
		return finishComponentResult(result, StatusCritical, fmt.Sprintf("%s: %s / %s", runtime.Name, runtime.State, runtime.Health), nowUTC(c.Clock))
	case health == "WARNING" || state != "RUNNING":
		result.Findings = []Finding{{Code: "runtime_degraded", Title: "WebLogic runtime is degraded", Detail: "The runtime is reachable but is not in the required healthy state", Severity: StatusWarning}}
		return finishComponentResult(result, StatusWarning, fmt.Sprintf("%s: %s / %s", runtime.Name, runtime.State, runtime.Health), nowUTC(c.Clock))
	default:
		result.Partial = true
		result.ErrorCode = "unknown_runtime_health"
		result.Findings = []Finding{{Code: "unknown_runtime_health", Title: "WebLogic runtime health is unknown", Detail: "The management response used an unsupported state or health value", Severity: StatusUnknown}}
		return finishComponentResult(result, StatusUnknown, fmt.Sprintf("%s: %s / %s", runtime.Name, runtime.State, runtime.Health), nowUTC(c.Clock))
	}
}

func AssessWebLogic(ctx context.Context, config WebLogicConfig, getter HTTPGetter) ComponentResult {
	return (WebLogicChecker{HTTP: getter}).Run(ctx, config)
}

type webLogicRuntime struct {
	Name   string
	State  string
	Health string
}

func parseWebLogicRuntimes(body []byte) ([]webLogicRuntime, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, errors.New("empty response")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("trailing response data")
	}
	result := make([]webLogicRuntime, 0)
	collectWebLogicRuntimes(value, &result)
	if len(result) == 0 {
		return nil, errors.New("no runtimes")
	}
	return result, nil
}

func collectWebLogicRuntimes(value any, result *[]webLogicRuntime) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			collectWebLogicRuntimes(item, result)
		}
	case map[string]any:
		name := mapValueString(typed, "name")
		state := mapValueString(typed, "state")
		health := mapValueString(typed, "healthState", "health", "healthStatus")
		if name != "" && (state != "" || health != "") {
			if health == "" {
				if nested, ok := mapValue(typed, "healthState"); ok {
					health = mapValueStringFromAny(nested, "state", "name", "value")
				}
			}
			*result = append(*result, webLogicRuntime{Name: name, State: state, Health: health})
		}
		for key, child := range typed {
			switch strings.ToLower(key) {
			case "items", "servers", "serverruntimes", "runtimes", "data", "results":
				collectWebLogicRuntimes(child, result)
			}
		}
	}
}

func mapValue(value map[string]any, keys ...string) (any, bool) {
	for _, key := range keys {
		for actual, child := range value {
			if strings.EqualFold(actual, key) {
				return child, true
			}
		}
	}
	return nil, false
}

func mapValueString(value map[string]any, keys ...string) string {
	child, ok := mapValue(value, keys...)
	if !ok {
		return ""
	}
	return mapValueStringFromAny(child, "value", "state", "name")
}

func mapValueStringFromAny(value any, keys ...string) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case fmt.Stringer:
		return strings.TrimSpace(typed.String())
	case map[string]any:
		for _, key := range keys {
			if child, ok := mapValue(typed, key); ok {
				if text := mapValueStringFromAny(child, keys...); text != "" {
					return text
				}
			}
		}
	}
	return ""
}

func normalizeToken(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	value = strings.ReplaceAll(value, "-", "_")
	value = strings.ReplaceAll(value, " ", "_")
	return value
}

func normalizeHealth(value string) string {
	value = normalizeToken(value)
	switch {
	case value == "OK", value == "HEALTH_OK", value == "HEALTHY", strings.HasSuffix(value, "_OK"):
		return "OK"
	case value == "FAILED", value == "CRITICAL", value == "HEALTH_FAILED", strings.Contains(value, "CRITICAL"), strings.Contains(value, "FAILED"):
		return "CRITICAL"
	case value == "WARNING", value == "WARN", value == "OVERLOADED", strings.Contains(value, "WARN"):
		return "WARNING"
	default:
		return "UNKNOWN"
	}
}
