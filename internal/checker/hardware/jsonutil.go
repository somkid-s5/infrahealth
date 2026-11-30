package hardware

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

func decodeObject(data []byte, maxBytes int) (map[string]any, error) {
	if len(data) > maxBytes {
		return nil, ErrResponseLimit
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON", ErrMalformed)
	}
	var trailing any
	if trailingErr := decoder.Decode(&trailing); trailingErr != io.EOF {
		return nil, fmt.Errorf("%w: trailing JSON", ErrMalformed)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: expected JSON object", ErrMalformed)
	}
	return object, nil
}

func decodeAny(data []byte, maxBytes int) (any, error) {
	if len(data) > maxBytes {
		return nil, ErrResponseLimit
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON", ErrMalformed)
	}
	return value, nil
}

func stringValue(object map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := object[key]; ok {
			switch typed := value.(type) {
			case string:
				if strings.TrimSpace(typed) != "" {
					return strings.TrimSpace(typed)
				}
			case json.Number:
				return typed.String()
			case float64:
				return strconv.FormatFloat(typed, 'f', -1, 64)
			case bool:
				return strconv.FormatBool(typed)
			}
		}
	}
	return ""
}

func objectValue(object map[string]any, keys ...string) map[string]any {
	for _, key := range keys {
		if value, ok := object[key].(map[string]any); ok {
			return value
		}
	}
	return nil
}

func arrayValue(object map[string]any, keys ...string) []any {
	for _, key := range keys {
		if value, ok := object[key].([]any); ok {
			return value
		}
	}
	return nil
}

func numberValue(object map[string]any, keys ...string) string {
	return stringValue(object, keys...)
}

func boolValue(object map[string]any, keys ...string) bool {
	for _, key := range keys {
		if value, ok := object[key]; ok {
			switch typed := value.(type) {
			case bool:
				return typed
			case string:
				return strings.EqualFold(typed, "true") || strings.EqualFold(typed, "yes")
			}
		}
	}
	return false
}

func healthFromValues(values ...string) HealthStatus {
	for _, value := range values {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "critical", "failed", "failure", "fault", "faulted", "error", "unhealthy", "down", "offline", "not ready":
			return StatusCritical
		}
	}
	for _, value := range values {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "warning", "warn", "degraded", "non-critical", "noncritical", "stale":
			return StatusWarning
		}
	}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "ok", "healthy", "normal", "online", "up", "ready", "running", "enabled", "optimal", "operational", "active", "pass":
		default:
			return StatusUnknown
		}
	}
	for _, value := range values {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "ok", "healthy", "normal", "online", "up", "ready", "running", "enabled", "optimal", "operational", "active", "pass":
			return StatusOK
		}
	}
	return StatusUnknown
}

func statusFromObject(object map[string]any) HealthStatus {
	if object == nil {
		return StatusUnknown
	}
	status := objectValue(object, "Status", "status", "healthStatus", "health_status")
	values := []string{}
	for _, candidate := range []map[string]any{status, object} {
		for _, key := range []string{"Health", "health", "HealthRollup", "healthRollup", "Status", "status", "condition", "health-state", "healthStatus", "health_status"} {
			values = append(values, stringValue(candidate, key))
		}
		// Presence or Enabled alone cannot prove health, but an explicitly
		// failed/degraded operational state must never be hidden by Health=OK.
		for _, key := range []string{"State", "state"} {
			state := stringValue(candidate, key)
			if severity := healthFromValues(state); severity == StatusCritical || severity == StatusWarning {
				values = append(values, state)
			}
		}
	}
	return healthFromValues(values...)
}

func nextPage(object map[string]any) bool {
	if stringValue(object, "Members@odata.nextLink", "@odata.nextLink") != "" {
		return true
	}
	links := objectValue(object, "_links", "links", "Links")
	if links != nil && (links["next"] != nil || links["Next"] != nil) {
		return true
	}
	for _, key := range []string{"next", "nextLink", "next_link", "has_more", "hasMore"} {
		if value, ok := object[key]; ok {
			if typed, ok := value.(bool); ok {
				return typed
			}
			if text, ok := value.(string); ok {
				return strings.TrimSpace(text) != ""
			}
		}
	}
	return false
}

func cappedArray(object map[string]any, limits Limits, keys ...string) ([]any, bool) {
	items := arrayValue(object, keys...)
	if len(items) <= limits.MaxItems {
		return items, false
	}
	return items[:limits.MaxItems], true
}

func addUniqueString(values *[]string, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	for _, existing := range *values {
		if existing == value {
			return
		}
	}
	*values = append(*values, value)
}

func componentStatus(object map[string]any) (status HealthStatus, missing bool) {
	state := strings.ToLower(stringValue(object, "State", "state", "Presence", "presence"))
	if state == "" {
		state = strings.ToLower(stringValue(objectValue(object, "Status", "status"), "State", "state"))
	}
	if state == "absent" || state == "not present" || state == "notpresent" || state == "missing" {
		return StatusUnknown, true
	}
	status = statusFromObject(object)
	// Enabled/present is inventory evidence, not proof of health.
	return status, false
}
