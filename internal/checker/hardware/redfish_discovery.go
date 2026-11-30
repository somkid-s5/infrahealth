package hardware

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// RedfishResourceReadPort accepts only validated, same-origin health resources.
// Keeping it separate lets older fixture ports continue to use fixed endpoints.
type RedfishResourceReadPort interface {
	GetRedfishResource(context.Context, string) (HTTPResponse, error)
}

func ValidRedfishResource(resource string) bool {
	u, err := url.Parse(resource)
	if err != nil || u.IsAbs() || u.Host != "" || u.User != nil || u.Fragment != "" || u.RawPath != "" || strings.ContainsAny(u.Path, "%\\") {
		return false
	}
	if path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") {
		return false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || parts[0] != "redfish" || parts[1] != "v1" {
		return false
	}
	for key, vals := range u.Query() {
		if key != "$skip" && key != "$top" && key != "page" && key != "$skiptoken" {
			return false
		}
		if len(vals) != 1 || len(vals[0]) > 256 {
			return false
		}
	}
	if len(parts) == 2 {
		return u.RawQuery == ""
	}
	switch strings.ToLower(parts[2]) {
	case "systems", "chassis":
	case "updateservice":
		if len(parts) < 4 || !strings.EqualFold(parts[3], "FirmwareInventory") {
			return false
		}
		return len(parts) <= 5
	default:
		return false
	}
	allowed := map[string]bool{}
	for _, name := range strings.Fields("processors memory power powersubsystem powersupplies thermal thermalsubsystem fans temperatures sensors storage drives volumes smartstorage arraycontrollers diskdrives logicaldrives physicaldrives ethernetinterfaces networkinterfaces networkadapters basenetworkadapters networkports ports networkdevicefunctions") {
		allowed[name] = true
	}
	for i := 4; i < len(parts); {
		if !allowed[strings.ToLower(parts[i])] {
			return false
		}
		i++
		// Singleton subsystems can link directly to a child collection, e.g.
		// PowerSubsystem/PowerSupplies/PSU1, without an intervening ID.
		if i < len(parts) && !allowed[strings.ToLower(parts[i])] {
			if strings.EqualFold(parts[i], "Actions") {
				return false
			}
			i++
		}
	}
	return true
}

func redfishCategory(resource string) string {
	p := strings.ToLower(resource)
	parts := strings.Split(strings.Trim(strings.SplitN(p, "?", 2)[0], "/"), "/")
	if len(parts) == 4 && parts[2] == "chassis" {
		return ""
	}
	switch {
	case strings.Contains(p, "firmwareinventory"):
		return "firmware"
	case strings.Contains(p, "network"), strings.Contains(p, "ethernet"), strings.Contains(p, "/ports"):
		return "network"
	case strings.Contains(p, "processor"):
		return "processors"
	case strings.Contains(p, "memory"):
		return "memory"
	case strings.Contains(p, "thermal"), strings.Contains(p, "fan"), strings.Contains(p, "temperature"), strings.Contains(p, "sensor"):
		return "thermal"
	case strings.Contains(p, "power"):
		return "power"
	case strings.Contains(p, "storage"), strings.Contains(p, "drive"), strings.Contains(p, "volume"):
		return "storage"
	}
	if len(parts) == 4 && parts[2] == "systems" {
		return "system"
	}
	return ""
}

func normalizedRedfishResource(address, resource string) string {
	u, err := url.Parse(resource)
	if err != nil {
		return ""
	}
	if u.IsAbs() {
		origin, err := url.Parse(address)
		if err != nil || !strings.EqualFold(u.Scheme, origin.Scheme) || !strings.EqualFold(u.Host, origin.Host) || u.User != nil {
			return ""
		}
		u.Scheme = ""
		u.Host = ""
		resource = u.String()
	}
	if !ValidRedfishResource(resource) {
		return ""
	}
	return resource
}

func redfishResourceKey(resource string) string {
	u, err := url.Parse(resource)
	if err != nil {
		return resource
	}
	key := strings.TrimSuffix(u.Path, "/")
	if u.RawQuery != "" {
		key += "?" + u.RawQuery
	}
	return key
}

func redfishLinks(value any, links map[string]bool, address string) {
	switch v := value.(type) {
	case []any:
		for _, child := range v {
			redfishLinks(child, links, address)
		}
	case map[string]any:
		for key, child := range v {
			if key == "Actions" {
				continue
			}
			if key == "@odata.id" || key == "Members@odata.nextLink" || key == "@odata.nextLink" {
				if link, ok := child.(string); ok {
					if normalized := normalizedRedfishResource(address, link); normalized != "" {
						links[normalized] = true
					}
				}
			} else {
				redfishLinks(child, links, address)
			}
		}
	}
}

func (a *RedfishAdapter) checkDiscovered(ctx context.Context, port RedfishResourceReadPort, r *HardwareResult) {
	limits := a.Target.limits()
	concurrentPort, concurrent := port.(interface{ ConcurrentRedfishReads() bool })
	concurrent = concurrent && concurrentPort.ConcurrentRedfishReads()
	type resourceResponse struct {
		response HTTPResponse
		err      error
	}
	fetch := func(resource string) resourceResponse {
		requestCtx, cancel := context.WithTimeout(ctx, limits.Timeout)
		defer cancel()
		response, err := port.GetRedfishResource(requestCtx, resource)
		return resourceResponse{response, err}
	}
	var prefetched chan resourceResponse
	queue := []string{"/redfish/v1/"}
	seen := map[string]bool{}
	pages := map[string]int{}
	expectedMembers := map[string]int{}
	collectedMembers := map[string]int{}
	compatibilityProbes := map[string]bool{}
	var systemReports []HealthStatus
	xccServerChassis := StatusUnknown
	systemDiscoveryIncomplete := false
	iloAMSNotDetected := false
	iloNetworkAggregate := false
	for len(queue) > 0 {
		resource := queue[0]
		queue = queue[1:]
		resourceKey := redfishResourceKey(resource)
		if seen[resourceKey] {
			continue
		}
		seen[resourceKey] = true
		if len(seen) > limits.MaxItems {
			r.Partial = true
			r.addFinding(Finding{Code: "redfish-resource-limit", Severity: StatusUnknown, Summary: "Redfish resource traversal reached its limit"})
			break
		}
		u, _ := url.Parse(resource)
		pathKey := strings.TrimSuffix(u.Path, "/")
		systemsCollection := strings.EqualFold(pathKey, "/redfish/v1/Systems")
		systemResource := redfishCategory(pathKey) == "system" || systemsCollection
		pages[pathKey]++
		if pages[pathKey] > limits.MaxPages {
			systemDiscoveryIncomplete = systemDiscoveryIncomplete || systemResource
			r.Partial = true
			r.addFinding(Finding{Code: "redfish-page-limit", Severity: StatusUnknown, Summary: "Redfish pagination reached its limit", Source: resource})
			continue
		}
		var fetched resourceResponse
		if prefetched != nil {
			fetched = <-prefetched
			prefetched = nil
		} else {
			// A queued sibling at the highest priority remains next even if
			// this response advertises more links. Pagination stays sequential.
			if concurrent && ctx.Err() == nil && len(queue) > 0 && len(seen) < limits.MaxItems {
				next := queue[0]
				if independentRedfishSiblings(resource, next) && !seen[redfishResourceKey(next)] {
					prefetched = make(chan resourceResponse, 1)
					go func(done chan<- resourceResponse) { done <- fetch(next) }(prefetched)
				}
			}
			fetched = fetch(resource)
		}
		response, err := fetched.response, fetched.err
		r.Collection.EndpointCount++
		var body []byte
		if err == nil {
			body, err = validateResponse(response, limits.MaxResponseSize)
		}
		var object map[string]any
		if err == nil {
			object, err = decodeObject(body, limits.MaxResponseSize)
		}
		if err != nil {
			systemDiscoveryIncomplete = systemDiscoveryIncomplete || systemResource
			// A non-advertised compatibility probe is not required when the
			// controller exposes complete standard network evidence instead.
			if compatibilityProbes[resource] && isNotFound(err) {
				continue
			}
			kind, message, retry := classifyPortError(err)
			r.Partial = true
			r.addFinding(Finding{Code: "redfish-resource-" + string(kind), Severity: StatusUnknown, Summary: message, Source: resource})
			if resource == "/redfish/v1/" {
				r.fail(kind, "redfish-root", message, retry)
				return
			}
			continue
		}
		r.Collection.PageCount++
		r.Collection.ResponseBytes += len(body)
		document, parseErr := parseGenericObject(object, "redfish:"+pathKey, redfishVendorHint(a.Target.Platform), redfishPlatformHint(a.Target.Platform), limits.MaxItems)
		category := redfishCategory(resource)
		if category == "system" {
			systemReports = append(systemReports, redfishDeviceStatus(object))
		}
		if a.Target.Platform == PlatformLenovoXCC && strings.EqualFold(pathKey, "/redfish/v1/Chassis/1") {
			switch stringValue(object, "ChassisType") {
			case "RackMount", "Blade", "StandAlone":
				xccServerChassis = redfishHealthStatus(stringValue(objectValue(object, "Status"), "Health"))
			}
		}
		if a.Target.Platform == PlatformHPEiLO && category == "system" {
			hpe := objectValue(objectValue(object, "Oem"), "Hpe")
			aggregate := objectValue(hpe, "AggregateHealthStatus")
			discovery := objectValue(hpe, "DeviceDiscoveryComplete")
			iloAMSNotDetected = strings.EqualFold(stringValue(aggregate, "AgentlessManagementService"), "Unavailable") && strings.EqualFold(stringValue(discovery, "AMSDeviceDiscovery"), "NoAMS")
			if network := objectValue(aggregate, "Network"); network != nil && statusFromObject(network) != StatusUnknown {
				iloNetworkAggregate = true
			}
		}
		_, isCollection := object["Members"].([]any)
		if isCollection {
			members := arrayValue(object, "Members")
			collectedMembers[pathKey] += len(members)
			if count, err := strconv.Atoi(stringValue(object, "Members@odata.count")); err == nil && count >= 0 {
				expectedMembers[pathKey] = count
			}
			if len(members) == 0 && !nextPage(object) && stringValue(object, "Members@odata.count") != "0" {
				r.Partial = true
			}
		}
		if parseErr == nil {
			// Pagination is followed explicitly, not treated as truncation of this page.
			r.mergeDocument(document)
			if category != "" && healthEvidence(document.Components) {
				r.cover(category, true, resource)
			}
		}
		typeName := stringValue(object, "@odata.type")
		metricsOnly := strings.HasPrefix(typeName, "#ThermalMetrics.") && !hasExplicitHealth(object)
		if a.Target.Platform == PlatformHPEiLO && !hasNonNullHealth(object) {
			if strings.HasPrefix(typeName, "#NetworkAdapter.") && objectValue(object, "NetworkPorts") != nil {
				if _, ok := object["Controllers"].([]any); ok {
					metricsOnly = true
				}
			}
			for _, prefix := range []string{"#HpePowerMeter.", "#HpeiLOFederatedGroupCapping.", "#NetworkInterface.", "#NetworkDeviceFunction."} {
				if strings.HasPrefix(typeName, prefix) {
					metricsOnly = true
					break
				}
			}
		}
		if category != "" && category != "firmware" && !isCollection && !metricsOnly && (parseErr != nil || len(document.Components) == 0) {
			r.Partial = true
			r.addFinding(Finding{Code: "redfish-resource-malformed", Severity: StatusUnknown, Summary: "Resource has no recognizable health evidence", Source: resource})
		}
		if members, ok := object["Members"].([]any); ok && len(members) == 0 && stringValue(object, "Members@odata.count") == "0" && !nextPage(object) {
			if category != "" {
				r.cover(category, true, resource)
			}
		}
		links := map[string]bool{}
		redfishLinks(object, links, a.Target.Address)
		for _, key := range []string{"Members@odata.nextLink", "@odata.nextLink"} {
			if next := stringValue(object, key); next != "" && (normalizedRedfishResource(a.Target.Address, next) == "" || seen[redfishResourceKey(normalizedRedfishResource(a.Target.Address, next))]) {
				systemDiscoveryIncomplete = systemDiscoveryIncomplete || systemResource
				r.Partial = true
				r.addFinding(Finding{Code: "redfish-next-link-rejected", Severity: StatusUnknown, Summary: "Pagination link was rejected by the read-only resource policy", Source: resource})
			}
		}
		for _, item := range arrayValue(object, "Members") {
			member, ok := item.(map[string]any)
			if systemsCollection && ok && stringValue(member, "@odata.id") == "" {
				systemReports = append(systemReports, redfishDeviceStatus(member))
			}
			if !ok || (stringValue(member, "@odata.id") != "" && normalizedRedfishResource(a.Target.Address, stringValue(member, "@odata.id")) == "") || (stringValue(member, "@odata.id") == "" && statusFromObject(member) == StatusUnknown) {
				systemDiscoveryIncomplete = systemDiscoveryIncomplete || systemResource
				r.Partial = true
			}
		}
		// iLO 5 exposes BaseNetworkAdapters under Systems; follow its advertised
		// OEM link, or probe that documented collection on the discovered system ID.
		if category == "system" && a.Target.Platform == PlatformHPEiLO {
			probe := strings.TrimSuffix(u.Path, "/") + "/BaseNetworkAdapters"
			if !links[probe] {
				compatibilityProbes[probe] = true
			}
			links[probe] = true
		}
		sorted := make([]string, 0, len(links))
		for link := range links {
			if !seen[redfishResourceKey(link)] {
				sorted = append(sorted, link)
			}
		}
		sort.Strings(sorted)
		if len(sorted) > limits.MaxItems {
			systemDiscoveryIncomplete = systemDiscoveryIncomplete || systemResource
			sorted = sorted[:limits.MaxItems]
			r.Partial = true
		}
		queue = append(queue, sorted...)
		// A chassis may expose hundreds of sensors. Visit the main hardware
		// collections and their members before that large inventory, so a
		// bounded run cannot miss CPU, RAM or disks just because sensors are
		// advertised first. Remaining resources still make the run partial.
		if len(sorted) != 0 {
			sort.SliceStable(queue, func(i, j int) bool {
				return redfishResourcePriority(queue[i]) < redfishResourcePriority(queue[j])
			})
		}
	}
	for resource, count := range expectedMembers {
		if collectedMembers[resource] != count {
			systemDiscoveryIncomplete = systemDiscoveryIncomplete || strings.EqualFold(resource, "/redfish/v1/Systems")
			r.Partial = true
			r.addFinding(Finding{Code: "redfish-member-count", Severity: StatusUnknown, Summary: "Collection member count does not match the collected evidence", Source: resource})
		}
	}
	for _, resource := range queue {
		systemDiscoveryIncomplete = systemDiscoveryIncomplete || redfishCategory(resource) == "system" || strings.EqualFold(strings.TrimSuffix(resource, "/"), "/redfish/v1/Systems")
	}
	if !systemDiscoveryIncomplete {
		r.setDeviceHealth(completeDeviceStatus(systemReports), "Redfish ComputerSystem (Status.HealthRollup)")
		if r.DeviceHealth == nil && len(systemReports) == 1 {
			r.setDeviceHealth(xccServerChassis, "Lenovo XCC Redfish Chassis/1 (Status.Health)")
		}
	}
	if a.Target.Platform == PlatformLenovoXCC {
		reconcileXCCAbsentDIMMSensors(r)
	}
	if a.Target.Platform == PlatformHPEiLO {
		reconcileILONetworkHealth(r)
	}
	bySource := map[string][]ComponentHealth{}
	for _, c := range r.Components {
		bySource[c.Source] = append(bySource[c.Source], c)
	}
	sources := make([]string, 0, len(bySource))
	for source := range bySource {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	for _, source := range sources {
		category := redfishCategory(strings.TrimPrefix(source, "redfish:"))
		if category != "" && healthEvidence(bySource[source]) {
			r.cover(category, true, source)
		}
	}
	if a.Target.Platform == PlatformHPEiLO && iloAMSNotDetected && !iloNetworkAggregate {
		markILONetworkHealthUnreported(r, a.Target.OptionalNetworkWithoutAMS)
	}
	for _, c := range r.Components {
		if c.Status == StatusUnknown && !c.Informational && !(c.Missing && c.Optional) && c.Kind != ComponentFirmware {
			r.Partial = true
		}
	}
}

func independentRedfishSiblings(first, second string) bool {
	if strings.ContainsAny(first, "?#") || strings.ContainsAny(second, "?#") ||
		redfishResourcePriority(first) != 0 || redfishResourcePriority(second) != 0 {
		return false
	}
	left := strings.TrimSuffix(first, "/")
	right := strings.TrimSuffix(second, "/")
	parent := left[:strings.LastIndex(left, "/")]
	return parent != "/redfish" && parent == right[:strings.LastIndex(right, "/")] &&
		redfishResourceKey(first) != redfishResourceKey(second)
}

func markILONetworkHealthUnreported(result *HardwareResult, allowSkip bool) {
	const source = "iLO system health"
	const reason = "iLO ไม่พบ AMS และไม่รายงานสุขภาพ Network รวม"
	var unreported []int
	for i, c := range result.Components {
		if c.Status != StatusUnknown || c.Informational || (c.Missing && c.Optional) {
			continue
		}
		if c.HealthUnreported {
			unreported = append(unreported, i)
		} else if redfishCategory(c.Source) == "network" || c.Name == "Oem.Hpe.AggregateHealthStatus.Network" {
			// An explicit unknown health value is still subject to the normal policy.
			allowSkip = false
		}
	}
	if len(unreported) == 0 {
		return
	}
	for i, check := range result.Coverage {
		if check.ID == "network" {
			result.Coverage[i] = Coverage{ID: check.ID, Status: StatusUnknown, Source: source, Reason: reason, Skipped: allowSkip}
			break
		}
	}
	if !allowSkip {
		result.addFinding(Finding{Code: "ilo-ams-not-detected", Severity: StatusUnknown, Summary: reason, Detail: "ตรวจสถานะ AMS บนเครื่องต้นทางและข้อมูล Network ใน iLO", Source: source})
		return
	}
	for _, i := range unreported {
		result.Components[i].Informational = true
	}
}

// iLO's Network aggregate is a device health verdict. Missing individual
// health stays visibly unreported, but is not a failed health check when that
// aggregate exists. Explicit unknown or degraded individual states remain.
func reconcileILONetworkHealth(result *HardwareResult) {
	var aggregate *ComponentHealth
	for i := range result.Components {
		c := &result.Components[i]
		if strings.EqualFold(c.Name, "Oem.Hpe.AggregateHealthStatus.Network") && strings.Contains(strings.ToLower(c.ID), "/oem/hpe/aggregatehealthstatus/network/") && redfishCategory(strings.TrimPrefix(c.Source, "redfish:")) == "system" && c.Status != StatusUnknown {
			aggregate = c
			break
		}
	}
	if aggregate == nil {
		return
	}
	result.cover("network", true, aggregate.Source)
	for i := range result.Components {
		c := &result.Components[i]
		if c.HealthUnreported && c.Status == StatusUnknown {
			c.Informational = true
		}
	}
}

var xccDIMMName = regexp.MustCompile(`(?i)^DIMM ([0-9]+)$`)
var xccDIMMSensorName = regexp.MustCompile(`(?i)^DIMM ([0-9]+) Temp$`)

// XCC reports separate disabled temperature sensors for confirmed empty DIMM
// slots. Only associate an exact DIMM number with an explicitly Absent memory
// resource; an installed DIMM or an unknown sensor remains unverified.
func reconcileXCCAbsentDIMMSensors(result *HardwareResult) {
	absent := map[string]bool{}
	for _, c := range result.Components {
		if c.Kind != ComponentMemory || !c.Missing || !c.Optional {
			continue
		}
		match := xccDIMMName.FindStringSubmatch(c.Name)
		if len(match) != 2 {
			continue
		}
		if strings.HasSuffix(strings.ToLower(strings.TrimSuffix(c.ID, "/")), "/memory/"+match[1]) {
			absent[match[1]] = true
		}
	}
	for i := range result.Components {
		c := &result.Components[i]
		if c.Status != StatusUnknown || !strings.EqualFold(strings.TrimSpace(c.State), "Disabled") {
			continue
		}
		name := xccDIMMSensorName.FindStringSubmatch(c.Name)
		if len(name) != 2 || !absent[name[1]] {
			continue
		}
		source := strings.ToLower(c.Source)
		if strings.Contains(source, "/chassis/") && (strings.Contains(source, "/sensors/") || strings.Contains(source, "/thermal")) {
			c.Missing = true
			c.Optional = true
		}
	}
}

func redfishResourcePriority(resource string) int {
	u, err := url.Parse(resource)
	if err != nil {
		return 2
	}
	for _, part := range strings.Split(strings.ToLower(u.Path), "/") {
		if part == "firmwareinventory" {
			return 2
		}
		if part == "sensors" {
			return 1
		}
	}
	return 0
}
