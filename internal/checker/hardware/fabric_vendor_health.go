package hardware

import (
	"encoding/xml"
	"regexp"
	"strings"
)

var fabricHealthLine = regexp.MustCompile(`(?im)^\s*(?:current switch policy status\s*:|switchstate\s*:|the overall switch status is)\s*([a-z]+)(?:\s*/\s*([a-z]+))?\s*$`)

// Parse the current vendor health only; MAPS history and event totals are not
// current hardware health. Unknown or conflicting states are not an all-clear.
func parseFabricVendorHealth(output string) (HealthStatus, bool) {
	matches := fabricHealthLine.FindAllStringSubmatch(output, -1)
	if len(matches) == 0 {
		return StatusUnknown, false
	}
	result := StatusOK
	for _, match := range matches {
		current := fabricDeviceStatus(match[1])
		if current == StatusUnknown {
			return StatusUnknown, false
		}
		result = WorstStatus(result, current)
	}
	return result, true
}

func fabricDeviceStatus(value string) HealthStatus {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "healthy", "ok", "good":
		return StatusOK
	case "marginal", "warning", "degraded":
		return StatusWarning
	case "down", "critical", "failed", "failure":
		return StatusCritical
	default:
		return StatusUnknown
	}
}

func fabricRESTDeviceStatus(body []byte, maxBytes int) HealthStatus {
	const key = "switch-status-policy-report"
	if object, err := decodeObject(body, maxBytes); err == nil {
		if response := objectValue(object, "Response"); response != nil {
			object = response
		}
		if report := objectValue(object, key, "brocade-maps:"+key); report != nil {
			return fabricDeviceStatus(stringValue(report, "switch-health"))
		}
		if reports := arrayValue(object, key, "brocade-maps:"+key); len(reports) == 1 {
			report, _ := reports[0].(map[string]any)
			return fabricDeviceStatus(stringValue(report, "switch-health"))
		}
		return StatusUnknown
	}
	var response struct {
		XMLName xml.Name `xml:"Response"`
		Reports []struct {
			Health string `xml:"switch-health"`
		} `xml:"switch-status-policy-report"`
	}
	if err := xml.Unmarshal(body, &response); err == nil && len(response.Reports) == 1 {
		return fabricDeviceStatus(response.Reports[0].Health)
	}
	return StatusUnknown
}
