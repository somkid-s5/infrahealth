package hardware

import (
	"context"
	"fmt"
	"strings"
)

// ValidLenovoSystemID ensures a discovered ID cannot change the read path.
func ValidLenovoSystemID(id string) bool {
	if id == "" || len(id) > 128 || id == "." || id == ".." {
		return false
	}
	for _, ch := range id {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_' || ch == '.') {
			return false
		}
	}
	return true
}

func (a *LenovoAdapter) collectLenovoDEDiscovered(ctx context.Context, port LenovoMemberReadPort, body []byte, limits Limits, result *HardwareResult) {
	value, err := decodeAny(body, limits.MaxResponseSize)
	systems, ok := value.([]any)
	if err != nil || !ok || len(systems) == 0 || len(systems) > limits.MaxItems {
		result.Partial = true
		result.addFinding(Finding{Code: "lenovo-systems-incomplete", Severity: StatusUnknown, Summary: "Storage system list is missing or incomplete"})
		return
	}
	complete := map[string]bool{"systems": true, "controllers": true, "drives": true, "power": true, "fans": true, "temperature": true, "memory": true, "ports": true}
	for index, raw := range systems {
		system, ok := raw.(map[string]any)
		if !ok {
			for k := range complete {
				complete[k] = false
			}
			continue
		}
		id := stringValue(system, "id")
		state := stringValue(system, "status", "health", "Health")
		status := normalizeLegacyArrayStatus(state)
		name := stringValue(system, "name", "id")
		if name == "" {
			name = fmt.Sprintf("array-%d", index+1)
		}
		result.addComponent(ComponentHealth{ID: "array/" + id, Name: name, Kind: ComponentStorage, Status: status, State: state, Source: "rest:/devmgr/v2/storage-systems", Supported: true})
		if status == StatusUnknown {
			complete["systems"] = false
		}
		if !ValidLenovoSystemID(id) {
			for key := range complete {
				if key != "systems" {
					complete[key] = false
				}
			}
			continue
		}
		for _, item := range []struct {
			key      string
			endpoint LenovoEndpoint
			kind     ComponentKind
		}{{"controllers", LenovoControllersEndpoint, ComponentController}, {"drives", LenovoDrivesEndpoint, ComponentDisk}} {
			resp, fetchErr := port.GetLenovoMembers(ctx, id, item.endpoint)
			result.Collection.EndpointCount++
			if fetchErr == nil {
				_, fetchErr = validateResponse(resp, limits.MaxResponseSize)
			}
			var members any
			if fetchErr == nil {
				members, fetchErr = decodeAny(resp.Body, limits.MaxResponseSize)
			}
			list, listOK := members.([]any)
			if fetchErr != nil || !listOK || len(list) > limits.MaxItems {
				complete[item.key] = false
				continue
			}
			result.Collection.PageCount++
			result.Collection.ResponseBytes += len(resp.Body)
			// An empty collection is complete only when the system reports zero.
			expected, hasExpected := 0, false
			if item.key == "drives" {
				_, hasExpected = system["driveCount"]
				expected = integerValue(system["driveCount"])
			} else if refs, found := system["controllers"].([]any); found {
				hasExpected = true
				expected = len(refs)
			}
			if (hasExpected && expected != len(list)) || (!hasExpected && len(list) == 0) {
				complete[item.key] = false
			}
			seen := map[string]bool{}
			for n, rawMember := range list {
				member, valid := rawMember.(map[string]any)
				if !valid {
					complete[item.key] = false
					continue
				}
				memberID := stringValue(member, "id", "controllerId", "driveRef", "controllerRef")
				if memberID == "" || seen[memberID] {
					complete[item.key] = false
					memberID = fmt.Sprintf("unknown-%d", n+1)
				}
				seen[memberID] = true
				state := stringValue(member, "status", "health", "Health")
				status := normalizeLegacyArrayStatus(state)
				if status == StatusUnknown {
					complete[item.key] = false
				}
				result.addComponent(ComponentHealth{ID: id + "/" + item.key + "/" + memberID, Name: memberID, Kind: item.kind, Status: status, State: state, Source: "rest:/devmgr/v2/storage-systems/" + id + "/" + item.key, Supported: true})
			}
		}
		a.collectLenovoDEInventory(ctx, port, id, limits, result, complete)
	}
	for _, key := range []string{"systems", "controllers", "drives", "power", "fans", "temperature", "memory", "ports"} {
		result.cover(key, complete[key], "Lenovo DE "+strings.TrimSpace(key))
		if !complete[key] {
			result.Partial = true
		}
	}
}

func (a *LenovoAdapter) collectLenovoDEInventory(ctx context.Context, port LenovoMemberReadPort, systemID string, limits Limits, result *HardwareResult, complete map[string]bool) {
	keys := []string{"power", "fans", "temperature", "memory", "ports"}
	resp, err := port.GetLenovoMembers(ctx, systemID, LenovoInventoryEndpoint)
	result.Collection.EndpointCount++
	if err == nil {
		_, err = validateResponse(resp, limits.MaxResponseSize)
	}
	var obj map[string]any
	if err == nil {
		obj, err = decodeObject(resp.Body, limits.MaxResponseSize)
	}
	if err != nil {
		for _, key := range keys {
			complete[key] = false
		}
		return
	}
	result.Collection.PageCount++
	result.Collection.ResponseBytes += len(resp.Body)
	for _, spec := range []struct {
		field, key string
		kind       ComponentKind
	}{{"powerSupplies", "power", ComponentPower}, {"fans", "fans", ComponentFan}, {"thermalSensors", "temperature", ComponentTemperature}, {"cacheMemoryDimms", "memory", ComponentMemory}} {
		items, ok := obj[spec.field].([]any)
		if !ok || len(items) == 0 || len(items) > limits.MaxItems {
			complete[spec.key] = false
			continue
		}
		seen := map[string]bool{}
		for n, raw := range items {
			m, ok := raw.(map[string]any)
			if !ok {
				complete[spec.key] = false
				continue
			}
			id := stringValue(m, "id", "cacheMemoryDimmRef", "fanRef", "powerSupplyRef", "thermalSensorRef")
			if id == "" || seen[id] {
				complete[spec.key] = false
				id = fmt.Sprintf("unknown-%d", n+1)
			}
			seen[id] = true
			state := stringValue(m, "status", "health", "Health")
			status := normalizeLegacyArrayStatus(state)
			if status == StatusUnknown {
				complete[spec.key] = false
			}
			result.addComponent(ComponentHealth{ID: systemID + "/" + spec.field + "/" + id, Name: id, Kind: spec.kind, Status: status, State: state, Source: "rest:/devmgr/v2/storage-systems/" + systemID + "/hardware-inventory", Supported: true})
		}
	}
	// Inventory can contain additional independently reported hardware health.
	// Preserve those findings even when controller and drive collections were OK.
	for _, spec := range []struct {
		field string
		kind  ComponentKind
	}{{"controllers", ComponentController}, {"drives", ComponentDisk}, {"batteries", ComponentOther}, {"hostBoards", ComponentOther}, {"supportCRUs", ComponentOther}, {"sfps", ComponentOther}} {
		items, present := obj[spec.field].([]any)
		if !present {
			continue
		}
		if len(items) > limits.MaxItems {
			complete["systems"] = false
			items = items[:limits.MaxItems]
		}
		for n, raw := range items {
			m, ok := raw.(map[string]any)
			if !ok {
				complete["systems"] = false
				continue
			}
			id := stringValue(m, "id", "controllerRef", "driveRef", "batteryRef", "hostBoardRef", "sfpRef", "supportCruRef")
			if id == "" {
				complete["systems"] = false
				id = fmt.Sprintf("unknown-%d", n+1)
			}
			state := stringValue(m, "status", "health", "Health")
			status := normalizeLegacyArrayStatus(state)
			if status == StatusUnknown {
				complete["systems"] = false
			}
			result.addComponent(ComponentHealth{ID: systemID + "/" + spec.field + "/" + id, Name: id, Kind: spec.kind, Status: status, State: state, Source: "rest:/devmgr/v2/storage-systems/" + systemID + "/hardware-inventory", Supported: true})
		}
	}
	portCount := 0
	for _, field := range []string{"fibrePorts", "iscsiPorts", "ethernetPorts"} {
		items, ok := obj[field].([]any)
		if !ok || len(items) > limits.MaxItems {
			complete["ports"] = false
			continue
		}
		seen := map[string]bool{}
		for n, raw := range items {
			m, ok := raw.(map[string]any)
			if !ok {
				complete["ports"] = false
				continue
			}
			portCount++
			id := stringValue(m, "id", "interfaceRef", "portId")
			if id == "" || seen[id] {
				complete["ports"] = false
				id = fmt.Sprintf("unknown-%d", n+1)
			}
			seen[id] = true
			link := stringValue(m, "linkStatus")
			linkKey := strings.ToLower(strings.TrimSpace(link))
			degraded, hasDegraded := m["isDegraded"].(bool)
			status := StatusOK
			if !hasDegraded || (linkKey != "up" && linkKey != "down" && linkKey != "online" && linkKey != "offline") {
				status = StatusUnknown
				complete["ports"] = false
			}
			if degraded {
				status = WorstStatus(status, StatusWarning)
			}
			result.addComponent(ComponentHealth{ID: systemID + "/" + field + "/" + id, Name: id, Kind: ComponentPort, Status: status, State: link, LinkStatus: link, Source: "rest:/devmgr/v2/storage-systems/" + systemID + "/hardware-inventory", Supported: true})
		}
	}
	if portCount == 0 {
		complete["ports"] = false
	}
}
