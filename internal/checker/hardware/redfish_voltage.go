package hardware

import (
	"encoding/json"
	"math"
	"strings"
)

func redfishNumber(value any) (float64, bool) {
	var n float64
	switch v := value.(type) {
	case json.Number:
		var err error
		n, err = v.Float64()
		if err != nil {
			return 0, false
		}
	case float64:
		n = v
	default:
		return 0, false
	}
	return n, !math.IsNaN(n) && !math.IsInf(n, 0)
}

// A voltage is evaluated only against thresholds supplied by that resource.
// A safe reading needs both critical bounds; a violated single bound can
// still be reported without inventing the missing opposite bound.
func redfishVoltageStatus(object map[string]any, path []string) HealthStatus {
	legacy := len(path) > 0 && strings.EqualFold(path[len(path)-1], "Voltages")
	if !legacy && !strings.EqualFold(stringValue(object, "ReadingType"), "Voltage") {
		return StatusUnknown
	}
	if !strings.EqualFold(stringValue(objectValue(object, "Status", "status"), "State", "state"), "Enabled") {
		return StatusUnknown
	}
	reading, ok := redfishNumber(object["Reading"])
	if legacy {
		reading, ok = redfishNumber(object["ReadingVolts"])
	}
	if !ok {
		return StatusUnknown
	}
	type bound struct {
		value  float64
		exists bool
	}
	var lower, upper bound
	result := StatusOK
	check := func(raw any, low bool, severity HealthStatus) {
		v, valid := redfishNumber(raw)
		if !valid {
			return
		}
		if severity == StatusCritical {
			if low && (!lower.exists || v > lower.value) {
				lower = bound{v, true}
			}
			if !low && (!upper.exists || v < upper.value) {
				upper = bound{v, true}
			}
		}
		if (low && reading <= v) || (!low && reading >= v) {
			result = WorstStatus(result, severity)
		}
	}
	for _, item := range []struct {
		key      string
		low      bool
		severity HealthStatus
	}{{"LowerThresholdFatal", true, StatusCritical}, {"UpperThresholdFatal", false, StatusCritical}, {"LowerThresholdCritical", true, StatusCritical}, {"UpperThresholdCritical", false, StatusCritical}, {"LowerThresholdNonCritical", true, StatusWarning}, {"UpperThresholdNonCritical", false, StatusWarning}} {
		check(object[item.key], item.low, item.severity)
	}
	thresholds := objectValue(object, "Thresholds")
	for _, item := range []struct {
		key      string
		low      bool
		severity HealthStatus
	}{{"LowerFatal", true, StatusCritical}, {"UpperFatal", false, StatusCritical}, {"LowerCritical", true, StatusCritical}, {"UpperCritical", false, StatusCritical}, {"LowerCaution", true, StatusWarning}, {"UpperCaution", false, StatusWarning}} {
		check(objectValue(thresholds, item.key)["Reading"], item.low, item.severity)
	}
	if lower.exists && upper.exists && lower.value >= upper.value {
		return WorstStatus(result, StatusUnknown)
	}
	if result == StatusOK && (!lower.exists || !upper.exists) {
		return StatusUnknown
	}
	return result
}
