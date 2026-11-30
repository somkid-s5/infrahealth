package domain

// HealthStatus is the only status vocabulary persisted by Desktop Console.
type HealthStatus string

const (
	StatusOK       HealthStatus = "OK"
	StatusWarning  HealthStatus = "WARNING"
	StatusCritical HealthStatus = "CRITICAL"
	StatusUnknown  HealthStatus = "UNKNOWN"
)

// validStatus is deliberately closed so a checker cannot persist a UI-only
// label such as HEALTHY or an implementation-specific status.
func (s HealthStatus) Valid() bool {
	switch s {
	case StatusOK, StatusWarning, StatusCritical, StatusUnknown:
		return true
	default:
		return false
	}
}

// Severity returns the precedence used when reducing child results into an
// overall Health Status. Higher values are worse.
func (s HealthStatus) Severity() int {
	switch s {
	case StatusOK:
		return 0
	case StatusUnknown:
		return 1
	case StatusWarning:
		return 2
	case StatusCritical:
		return 3
	default:
		return 1
	}
}

// AggregateStatus applies the single domain policy for overall status:
// CRITICAL > WARNING > UNKNOWN > OK. Empty input is UNKNOWN because no
// evidence is not evidence of health.
func AggregateStatus(statuses ...HealthStatus) HealthStatus {
	if len(statuses) == 0 {
		return StatusUnknown
	}
	result := StatusOK
	for _, status := range statuses {
		if !status.Valid() {
			status = StatusUnknown
		}
		if status.Severity() > result.Severity() {
			result = status
		}
	}
	return result
}

// NormalizeStatus makes an untrusted checker status safe to persist.
func NormalizeStatus(status HealthStatus) HealthStatus {
	if status.Valid() {
		return status
	}
	return StatusUnknown
}
