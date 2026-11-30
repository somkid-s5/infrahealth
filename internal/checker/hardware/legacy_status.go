package hardware

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// The previous desktop collector consumed a small, stable subset of each
// vendor's payload. Keep these parsers explicit so vendor-specific response
// shapes do not get lost in the generic inventory parser.

func parseLegacyLenovoDE(data []byte, limits Limits) ([]ComponentHealth, error) {
	value, err := decodeAny(data, limits.normalized().MaxResponseSize)
	if err != nil {
		return nil, err
	}
	components := make([]ComponentHealth, 0)
	statuses := make([]HealthStatus, 0)
	remaining := limits.normalized().MaxItems
	for index, record := range legacyRecords(value, limits.normalized().MaxItems) {
		if remaining <= 0 {
			break
		}
		remaining--
		if statusText := stringValue(record, "status", "health", "Health"); statusText != "" {
			if legacyUnsupportedState(statusText) {
				return nil, ErrMalformed
			}
			status := normalizeLegacyArrayStatus(statusText)
			name := stringValue(record, "name", "id")
			if name == "" {
				name = fmt.Sprintf("array-%d", index+1)
			}
			components = append(components, ComponentHealth{ID: name, Name: name, Kind: ComponentStorage, Status: status, State: statusText, Source: "rest:/devmgr/v2/storage-systems", Supported: true})
			statuses = append(statuses, status)
		} else {
			components = append(components, ComponentHealth{ID: fmt.Sprintf("array-%d", index+1), Name: "Array health unavailable", Kind: ComponentStorage, Status: StatusUnknown, Supported: true})
			statuses = append(statuses, StatusUnknown)
		}
		controllers := arrayValue(record, "controllers")
		for controllerIndex, item := range boundedItems(controllers, remaining) {
			if remaining <= 0 {
				break
			}
			remaining--
			controller, ok := item.(map[string]any)
			if !ok {
				return nil, ErrMalformed
			}
			statusText, ok := controller["status"].(string)
			if !ok {
				components = append(components, ComponentHealth{ID: fmt.Sprintf("controller-%d-%d", index+1, controllerIndex+1), Name: "Controller health unavailable", Kind: ComponentController, Status: StatusUnknown, Supported: true})
				statuses = append(statuses, StatusUnknown)
				continue
			}
			if legacyUnsupportedState(statusText) {
				return nil, ErrMalformed
			}
			status := normalizeLegacyArrayStatus(statusText)
			name := stringValue(controller, "name", "id")
			if name == "" {
				name = fmt.Sprintf("controller-%d-%d", index+1, controllerIndex+1)
			}
			components = append(components, ComponentHealth{ID: name, Name: name, Kind: ComponentController, Status: status, State: statusText, Source: "rest:/devmgr/v2/storage-systems", Supported: true})
			statuses = append(statuses, status)
		}
		for _, key := range []string{"pools", "volumes", "drives"} {
			for childIndex, item := range boundedItems(arrayValue(record, key), remaining) {
				remaining--
				child, ok := item.(map[string]any)
				if !ok {
					return nil, ErrMalformed
				}
				state := stringValue(child, "status", "health", "Health")
				name := stringValue(child, "id", "name")
				if name == "" {
					name = fmt.Sprintf("%s-%d", key, childIndex)
				}
				status := normalizeLegacyArrayStatus(state)
				components = append(components, ComponentHealth{ID: key + "/" + name, Name: name, Kind: classifyKind([]string{key}), Status: status, State: state, Source: "rest:/devmgr/v2/storage-systems", Supported: true})
				statuses = append(statuses, status)
			}
		}
	}
	if len(statuses) == 0 {
		return nil, ErrMalformed
	}
	return components, nil
}

// IsLegacyLenovoDEHealthPayload reports whether a response contains at least
// one recognized array or controller health state. The bridge uses this to
// continue to the fixed legacy TLS port when the default port returns an
// unrelated JSON document such as a login or API status envelope.
func IsLegacyLenovoDEHealthPayload(data []byte) bool {
	components, err := parseLegacyLenovoDE(data, Limits{})
	if err != nil {
		return false
	}
	for _, component := range components {
		if component.Status != StatusUnknown {
			return true
		}
	}
	return false
}

func legacyUnsupportedState(value string) bool {
	text := strings.ToLower(strings.TrimSpace(value))
	return strings.Contains(text, "unsupported") || strings.Contains(text, "not supported") || strings.Contains(text, "legacy-only")
}

func normalizeLegacyArrayStatus(value string) HealthStatus {
	text := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(value, "_", " ")))
	switch text {
	case "optimal", "ok", "healthy", "normal", "online", "up", "available":
		return StatusOK
	case "warning", "degraded", "needs attention", "partially optimal", "recovering":
		return StatusWarning
	case "failed", "failure", "offline", "down", "inaccessible", "critical", "error":
		return StatusCritical
	default:
		return StatusUnknown
	}
}

func legacyRecords(value any, limit int) []map[string]any {
	switch typed := value.(type) {
	case []any:
		if limit <= 0 || limit > len(typed) {
			limit = len(typed)
		}
		records := make([]map[string]any, 0, limit)
		for _, item := range typed[:limit] {
			if record, ok := item.(map[string]any); ok {
				records = append(records, record)
			}
		}
		return records
	case map[string]any:
		if records := arrayValue(typed, "records"); records != nil {
			if limit <= 0 || limit > len(records) {
				limit = len(records)
			}
			out := make([]map[string]any, 0, limit)
			for _, item := range records[:limit] {
				if record, ok := item.(map[string]any); ok {
					out = append(out, record)
				}
			}
			return out
		}
		return []map[string]any{typed}
	default:
		return nil
	}
}

func boundedItems(items []any, limit int) []any {
	if limit <= 0 {
		return nil
	}
	if len(items) <= limit {
		return items
	}
	return items[:limit]
}

func parseLegacyONTAPStatuses(data []byte, limits Limits) ([]HealthStatus, error) {
	value, err := decodeAny(data, limits.normalized().MaxResponseSize)
	if err != nil {
		return nil, err
	}
	statuses := make([]HealthStatus, 0)
	remaining := limits.normalized().MaxItems
	collectONTAPStates(value, 0, &remaining, &statuses, nil)
	if remaining <= 0 {
		statuses = append(statuses, StatusUnknown)
	}
	if len(statuses) == 0 {
		return nil, ErrMalformed
	}
	return statuses, nil
}

func collectONTAPStates(value any, depth int, remaining *int, statuses *[]HealthStatus, path []string) {
	if depth > 64 || *remaining <= 0 {
		return
	}
	*remaining--
	switch typed := value.(type) {
	case map[string]any:
		for _, key := range sortedLegacyKeys(typed) {
			child := typed[key]
			switch state := child.(type) {
			case string:
				if isONTAPStateKey(key) && strings.TrimSpace(state) != "" {
					operation := strings.ToLower(strings.Join(path, "/"))
					idleHA := strings.EqualFold(key, "state") && ((strings.Contains(operation, "/giveback") && state == "nothing_to_giveback") || (strings.Contains(operation, "/takeover") && state == "not_attempted"))
					if !idleHA {
						*statuses = append(*statuses, normalizeLegacyONTAPStatus(state))
					}
				}
			case json.Number:
				if isONTAPStateKey(key) {
					*statuses = append(*statuses, StatusUnknown)
				}
			case bool:
				if strings.EqualFold(key, "healthy") || strings.EqualFold(key, "health") {
					if state {
						*statuses = append(*statuses, StatusOK)
					} else {
						*statuses = append(*statuses, StatusCritical)
					}
				}
			}
			if key == "records" {
				for _, record := range arrayValue(typed, "records") {
					before := len(*statuses)
					collectONTAPStates(record, depth+1, remaining, statuses, append(path, key))
					if len(*statuses) == before {
						*statuses = append(*statuses, StatusUnknown)
					}
					if *remaining <= 0 {
						break
					}
				}
			} else {
				collectONTAPStates(child, depth+1, remaining, statuses, append(path, key))
			}
		}
	case []any:
		for _, child := range typed {
			if *remaining <= 0 {
				return
			}
			collectONTAPStates(child, depth+1, remaining, statuses, path)
		}
	}
}

func isONTAPStateKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "state", "status", "health", "health-state":
		return true
	default:
		return false
	}
}

func normalizeLegacyONTAPStatus(value string) HealthStatus {
	text := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(value, "_", "-")))
	switch text {
	case "up", "online", "normal", "ok", "healthy", "running", "available", "active", "present":
		return StatusOK
	case "warning", "degraded", "partial", "rebuilding", "maintenance":
		return StatusWarning
	case "down", "offline", "failed", "failure", "fault", "faulted", "error", "broken", "unreachable":
		return StatusCritical
	default:
		return StatusUnknown
	}
}

func parseLegacyILOMHealth(data []byte, limits Limits) ([]HealthStatus, error) {
	value, err := decodeAny(data, limits.normalized().MaxResponseSize)
	if err != nil {
		return nil, err
	}
	statuses := make([]HealthStatus, 0)
	remaining := limits.normalized().MaxItems
	collectILOMHealth(value, 0, &remaining, &statuses)
	return statuses, nil
}

func collectILOMHealth(value any, depth int, remaining *int, statuses *[]HealthStatus) {
	if depth > 64 || *remaining <= 0 {
		return
	}
	*remaining--
	switch typed := value.(type) {
	case map[string]any:
		for _, key := range sortedLegacyKeys(typed) {
			child := typed[key]
			if strings.EqualFold(key, "health") || strings.EqualFold(key, "HealthRollup") || strings.EqualFold(key, "status") || strings.EqualFold(key, "health-state") {
				if text, ok := child.(string); ok {
					*statuses = append(*statuses, normalizeLegacyILOMStatus(text))
				}
			}
			collectILOMHealth(child, depth+1, remaining, statuses)
		}
	case []any:
		for _, child := range typed {
			collectILOMHealth(child, depth+1, remaining, statuses)
		}
	}
}

func sortedLegacyKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func normalizeLegacyILOMStatus(value string) HealthStatus {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "ok", "healthy", "normal":
		return StatusOK
	case "warning", "degraded", "predictive failure":
		return StatusWarning
	case "service required", "critical", "failed", "faulted", "failure":
		return StatusCritical
	default:
		return StatusUnknown
	}
}

func parseLegacyPrimeraSystem(data []byte, limits Limits) (map[string]any, ComponentHealth, error) {
	object, err := decodeObject(data, limits.normalized().MaxResponseSize)
	if err != nil {
		return nil, ComponentHealth{}, err
	}
	totalNodes := integerValue(object["totalNodes"])
	if totalNodes <= 0 || len(arrayValue(object, "onlineNodes")) > limits.normalized().MaxItems || len(arrayValue(object, "clusterNodes")) > limits.normalized().MaxItems {
		return nil, ComponentHealth{}, ErrMalformed
	}
	onlineNodes := stringSet(boundedItems(arrayValue(object, "onlineNodes"), limits.normalized().MaxItems))
	expectedNodes := stringSet(boundedItems(arrayValue(object, "clusterNodes"), limits.normalized().MaxItems))
	if len(expectedNodes) == 0 && totalNodes > 0 {
		for index := 0; index < totalNodes && index < limits.normalized().MaxItems; index++ {
			expectedNodes[strconv.Itoa(index)] = struct{}{}
		}
	}

	status := StatusOK
	for expected := range expectedNodes {
		if _, online := onlineNodes[expected]; !online {
			status = StatusCritical
			break
		}
	}
	if len(onlineNodes) == 0 && totalNodes > 0 {
		status = StatusCritical
	}
	component := ComponentHealth{ID: "node", Name: "node", Kind: ComponentController, Status: status, Source: "rest:/api/v1/system", Supported: true}
	return object, component, nil
}

func parseLegacyPrimeraMembers(data []byte, limits Limits, memberKey string, kind ComponentKind) ([]ComponentHealth, error) {
	object, err := decodeObject(data, limits.normalized().MaxResponseSize)
	if err != nil {
		return nil, err
	}
	if _, ok := object["members"].([]any); !ok {
		return nil, ErrMalformed
	}
	if len(arrayValue(object, "members")) == 0 {
		if _, ok := object["total"]; !ok || integerValue(object["total"]) != 0 {
			return nil, ErrMalformed
		}
	}
	members := boundedItems(arrayValue(object, "members"), limits.normalized().MaxItems)
	components := make([]ComponentHealth, 0, len(members))
	for index, item := range members {
		member, ok := item.(map[string]any)
		if !ok {
			return nil, ErrMalformed
		}
		if memberKey == "ports" {
			component := parsePrimeraPort(member, index)
			components = append(components, component)
			continue
		}
		state := integerValue(member["state"])
		failed := len(arrayValue(member, "failedStates")) > 0
		degraded := len(arrayValue(member, "degradedStates")) > 0
		status := StatusUnknown
		switch {
		case state == 3 || failed:
			status = StatusCritical
		case state == 2 || degraded:
			status = StatusWarning
		case state == 1:
			status = StatusOK
		}
		name := stringValue(member, "name", "id", "position")
		if name == "" {
			name = fmt.Sprintf("%s-%d", memberKey, index+1)
		}
		components = append(components, ComponentHealth{ID: name, Name: name, Kind: kind, Status: status, State: strconv.Itoa(state), Source: "rest:/api/v1/" + memberKey, Supported: true})
	}
	return components, nil
}

// WSAPI port linkState has its own enumeration; it is not the volume state.
// Port position is the vendor's stable node:slot:cardPort identity.
func parsePrimeraPort(member map[string]any, index int) ComponentHealth {
	name := fmt.Sprintf("Port %d", index+1)
	id := fmt.Sprintf("ports/unknown-%d", index+1)
	if pos, ok := member["portPos"].(map[string]any); ok {
		node, n := boundedNonnegativeNumber(pos["node"])
		slot, s := boundedNonnegativeNumber(pos["slot"])
		card, p := boundedNonnegativeNumber(pos["cardPort"])
		if n && s && p {
			name = fmt.Sprintf("Port %d:%d:%d", node, slot, card)
			id = fmt.Sprintf("ports/%d:%d:%d", node, slot, card)
		}
	}
	state, found := member["linkState"]
	status := StatusUnknown
	link := ""
	text := ""
	if found {
		v := integerValue(state)
		text = strconv.Itoa(v)
		switch v {
		case 4:
			status = StatusOK
			link = "LinkUp"
		case 5, 10:
			status = StatusOK
			link = "LinkDown"
		case 6, 11:
			status = StatusCritical
		case 1, 2, 3, 9, 12:
			status = StatusWarning
		}
	}
	if strings.HasPrefix(id, "ports/unknown-") {
		status = WorstStatus(status, StatusUnknown)
	}
	if len(arrayValue(member, "failedStates")) > 0 {
		status = StatusCritical
	} else if len(arrayValue(member, "degradedStates")) > 0 {
		status = WorstStatus(status, StatusWarning)
	}
	return ComponentHealth{ID: id, Name: name, Kind: ComponentPort, Status: status, State: text, LinkStatus: link, Source: "rest:/api/v1/ports", Supported: true}
}

func boundedNonnegativeNumber(v any) (int, bool) {
	var n int64
	switch x := v.(type) {
	case json.Number:
		var err error
		n, err = x.Int64()
		if err != nil {
			return 0, false
		}
	case float64:
		if math.Trunc(x) != x || x < 0 || x > 999 {
			return 0, false
		}
		n = int64(x)
	default:
		return 0, false
	}
	if n < 0 || n > 999 {
		return 0, false
	}
	return int(n), true
}

func integerValue(value any) int {
	switch typed := value.(type) {
	case json.Number:
		parsed, _ := typed.Int64()
		return int(parsed)
	case float64:
		if typed <= math.MaxInt && typed >= math.MinInt {
			return int(typed)
		}
	case string:
		parsed, _ := strconv.Atoi(strings.TrimSpace(typed))
		return parsed
	}
	return 0
}

func floatValue(value any) float64 {
	switch typed := value.(type) {
	case json.Number:
		parsed, _ := typed.Float64()
		return parsed
	case float64:
		return typed
	case string:
		parsed, _ := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed
	}
	return 0
}

func stringSet(values []any) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		var text string
		switch typed := value.(type) {
		case string:
			text = strings.TrimSpace(typed)
		case json.Number:
			text = typed.String()
		case float64:
			text = strconv.FormatFloat(typed, 'f', -1, 64)
		}
		if text != "" && text != "<nil>" {
			set[text] = struct{}{}
		}
	}
	return set
}

func primeraCapacityStatus(object map[string]any) HealthStatus {
	if floatValue(object["failedCapacityMiB"]) > 0 {
		return StatusWarning
	}
	return StatusOK
}
