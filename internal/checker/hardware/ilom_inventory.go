package hardware

import (
	"context"
	"path"
	"strings"
)

func ilomHasTarget(object map[string]any, name string) bool {
	for _, raw := range arrayValue(object, "Targets") {
		if target, ok := raw.(map[string]any); ok && strings.EqualFold(stringValue(target, "name"), name) {
			return true
		}
	}
	return false
}

// Follow only the fixed read-only collections advertised by the parent. The
// target's URI is checked against the reviewed path before issuing any GET.
func (a *ILOMAdapter) collectILOMAdvertisedItems(ctx context.Context, parent map[string]any, endpoint ILOMEndpoint, limits Limits, result *HardwareResult) bool {
	specs := map[ILOMEndpoint]struct {
		name     string
		endpoint ILOMEndpoint
		kind     ComponentKind
	}{
		ILOMProcessorsEndpoint: {"CPUs", ILOMCPUCollectionEndpoint, ComponentCPU},
		ILOMMemoryEndpoint:     {"DIMMs", ILOMMemoryCollectionEndpoint, ComponentMemory},
		ILOMPowerEndpoint:      {"Power_Supplies", ILOMPowerCollectionEndpoint, ComponentPower},
		ILOMFansEndpoint:       {"Fans", ILOMFansCollectionEndpoint, ComponentFan},
		ILOMStorageEndpoint:    {"Disks", ILOMDiskCollectionEndpoint, ComponentDisk},
	}
	spec, ok := specs[endpoint]
	if !ok {
		return false
	}
	var advertised string
	advertisedFound := false
	for _, raw := range arrayValue(parent, "Targets") {
		if target, ok := raw.(map[string]any); ok && strings.EqualFold(stringValue(target, "name"), spec.name) {
			advertisedFound = true
			advertised = stringValue(target, "uri")
			break
		}
	}
	if !advertisedFound {
		return false
	}
	reviewed := strings.TrimSuffix(spec.endpoint.ReviewedPath(), "/collection")
	if strings.TrimSuffix(advertised, "/") != reviewed {
		result.Partial = true
		result.addFinding(Finding{Code: "ilom-" + string(endpoint) + "-inventory-path", Severity: StatusUnknown, Summary: "Hardware inventory path could not be verified"})
		return true
	}
	requestCtx, cancel := context.WithTimeout(ctx, limits.Timeout)
	response, err := a.Port.GetILOM(requestCtx, spec.endpoint, 1)
	cancel()
	result.Collection.EndpointCount++
	var body []byte
	if err == nil {
		body, err = validateResponse(response, limits.MaxResponseSize)
	}
	var object map[string]any
	if err == nil {
		object, err = decodeObject(body, limits.MaxResponseSize)
	}
	items, valid := object["Collection"].([]any)
	if err != nil || !valid || len(items) > limits.MaxItems {
		result.Partial = true
		result.addFinding(Finding{Code: "ilom-" + string(endpoint) + "-inventory-incomplete", Severity: StatusUnknown, Summary: "Hardware inventory could not be read", Source: spec.endpoint.ReviewedPath()})
		return true
	}
	result.Collection.PageCount++
	result.Collection.ResponseBytes += len(body)
	countField := map[ILOMEndpoint]string{ILOMProcessorsEndpoint: "installed_cpus", ILOMMemoryEndpoint: "installed_dimms", ILOMPowerEndpoint: "installed_power_supplies", ILOMFansEndpoint: "installed_chassis_fans", ILOMStorageEndpoint: "installed_disks"}[endpoint]
	if count, exists := parent[countField]; exists && count != nil {
		expected, validCount := boundedNonnegativeNumber(count)
		if !validCount || (endpoint == ILOMFansEndpoint && len(items) < expected) || (endpoint != ILOMFansEndpoint && len(items) != expected) {
			result.Partial = true
			result.addFinding(Finding{Code: "ilom-" + string(endpoint) + "-inventory-count", Severity: StatusUnknown, Summary: "Hardware inventory count does not match the system report", Source: spec.endpoint.ReviewedPath()})
		}
	}
	seen := map[string]bool{}
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			result.Partial = true
			continue
		}
		id := stringValue(item, "Target")
		if !strings.HasPrefix(id, reviewed+"/") || strings.ContainsAny(id, "?%#\\") || path.Clean(id) != id || seen[id] {
			result.Partial = true
			continue
		}
		seen[id] = true
		state := stringValue(item, "health")
		status := normalizeLegacyILOMStatus(state)
		if status == StatusUnknown {
			result.Partial = true
		}
		name := strings.ReplaceAll(path.Base(id), "_", " ")
		result.addComponent(ComponentHealth{ID: id, Name: name, Kind: spec.kind, Status: status, State: state, Details: stringValue(item, "health_details"), Source: spec.endpoint.ReviewedPath(), Supported: true})
	}
	return true
}
