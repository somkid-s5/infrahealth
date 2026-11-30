package servicechecks

import (
	"context"
	"fmt"
	"time"
)

type HTTPHealthConfig struct {
	ID, Name, Endpoint, CredentialProfileID string
	ExpectedStatus                          int
	Timeout                                 time.Duration
	Transport                               TransportPolicy
}

func ValidateHTTPHealthConfig(config HTTPHealthConfig) []ValidationError {
	var issues []ValidationError
	if err := validateEndpointPolicy(config.Endpoint, config.Transport); err != nil {
		issues = append(issues, ValidationError{Field: "endpoint", Code: "invalid_transport", Message: err.Error()})
	}
	if code := config.ExpectedStatus; code != 0 && (code < 200 || code > 599) {
		issues = append(issues, ValidationError{Field: "expectedStatus", Code: "invalid", Message: "Expected status must be between 200 and 599"})
	}
	return issues
}

func RunHTTPHealth(ctx context.Context, config HTTPHealthConfig, getter HTTPGetter, clock Clock) ComponentResult {
	result := newComponentResult("http-health", config.ID, config.Name, "", nowUTC(clock))
	result.CollectionMethod = "read-only HTTP GET"
	result.TransportRisk = config.Transport.RiskFor(config.Endpoint)
	if len(ValidateHTTPHealthConfig(config)) != 0 || getter == nil {
		result.Partial, result.ErrorCode = true, "invalid_configuration"
		return finishComponentResult(result, StatusUnknown, "HTTP health check configuration is incomplete", nowUTC(clock))
	}

	operation, cancel := targetContext(ctx, config.Timeout)
	defer cancel()
	response, err := getter.Get(operation, HTTPRequest{URL: config.Endpoint, CredentialRef: config.CredentialProfileID})
	if err != nil {
		result.Partial, result.ErrorCode = true, "connection_failed"
		if requestDeadlineError(operation, err) {
			result.ErrorCode = "timeout"
			return finishComponentResult(result, StatusUnknown, timeoutSummary(), nowUTC(clock))
		}
		return finishComponentResult(result, StatusUnknown, "The configured endpoint could not be reached", nowUTC(clock))
	}
	code := response.StatusCode
	result.Measurements["response_code"] = code
	expected := config.ExpectedStatus
	if (expected == 0 && code >= 200 && code < 300) || (expected != 0 && code == expected) {
		return finishComponentResult(result, StatusOK, fmt.Sprintf("Endpoint returned HTTP %d", code), nowUTC(clock))
	}
	result.ErrorCode = "unexpected_http_status"
	summary := fmt.Sprintf("Endpoint returned unexpected HTTP status %d", code)
	result.Findings = append(result.Findings, Finding{Code: result.ErrorCode, Title: "Unexpected HTTP status", Detail: summary, Severity: StatusWarning})
	return finishComponentResult(result, StatusWarning, summary, nowUTC(clock))
}
