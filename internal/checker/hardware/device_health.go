package hardware

import "strings"

func (r *HardwareResult) setDeviceHealth(status HealthStatus, source string) {
	if status.Valid() && status != StatusUnknown {
		r.DeviceHealth = &DeviceHealth{Status: status, Source: source}
	}
}

// Each member must report its own overall health before a collection can
// supply a verdict for the whole target.
func completeDeviceStatus(statuses []HealthStatus) HealthStatus {
	for _, status := range statuses {
		if !status.Valid() || status == StatusUnknown {
			return StatusUnknown
		}
	}
	return WorstStatus(statuses...)
}

func redfishDeviceStatus(object map[string]any) HealthStatus {
	return redfishHealthStatus(stringValue(objectValue(object, "Status"), "HealthRollup"))
}

func redfishHealthStatus(value string) HealthStatus {
	switch strings.ToLower(value) {
	case "ok":
		return StatusOK
	case "warning":
		return StatusWarning
	case "critical":
		return StatusCritical
	default:
		return StatusUnknown
	}
}
