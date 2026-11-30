package hardware

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

type parsedDocument struct {
	Vendor      string
	Model       string
	Platform    string
	Inventory   map[string]string
	Components  []ComponentHealth
	Firmware    []FirmwareRecord
	Evidence    []Evidence
	HasNext     bool
	Truncated   bool
	Unsupported []string
}

func newParsedDocument() parsedDocument {
	return parsedDocument{Inventory: make(map[string]string)}
}

func (r *HardwareResult) mergeDocument(document parsedDocument) {
	if r.Vendor == "" {
		r.Vendor = document.Vendor
	}
	if r.Model == "" {
		r.Model = document.Model
	}
	if r.Platform == "" {
		r.Platform = document.Platform
	}
	if r.Inventory == nil {
		r.Inventory = make(map[string]string)
	}
	for key, value := range document.Inventory {
		if _, exists := r.Inventory[key]; !exists && strings.TrimSpace(value) != "" {
			r.Inventory[key] = value
		}
	}
	for _, component := range document.Components {
		r.addComponent(component)
	}
	for _, firmware := range document.Firmware {
		duplicate := false
		for _, existing := range r.Firmware {
			if existing.Name == firmware.Name && existing.Version == firmware.Version {
				duplicate = true
				break
			}
		}
		if !duplicate {
			r.Firmware = append(r.Firmware, firmware)
		}
	}
	r.Evidence = appendUniqueEvidence(r.Evidence, document.Evidence...)
	if document.Truncated {
		r.Partial = true
		r.Collection.Truncated = true
		r.addFinding(Finding{Code: "pagination-truncated", Severity: StatusUnknown, Summary: "Response pagination was bounded before all pages were collected"})
	}
	for _, unsupported := range document.Unsupported {
		r.addUnsupported(unsupported)
	}
}

func appendUniqueEvidence(existing []Evidence, additions ...Evidence) []Evidence {
	for _, addition := range additions {
		duplicate := false
		for _, current := range existing {
			if current.Key == addition.Key && current.Value == addition.Value {
				duplicate = true
				break
			}
		}
		if !duplicate && strings.TrimSpace(addition.Key) != "" {
			existing = append(existing, addition)
		}
	}
	return existing
}

func classifyKind(path []string) ComponentKind {
	for i := len(path) - 1; i >= 0; i-- {
		key := strings.ToLower(path[i])
		switch {
		case strings.Contains(key, "processor"), strings.Contains(key, "cpu"):
			return ComponentCPU
		case strings.Contains(key, "memory"), strings.Contains(key, "dimm"), strings.Contains(key, "ram"):
			return ComponentMemory
		case strings.Contains(key, "power"), strings.Contains(key, "psu"), strings.Contains(key, "supply"):
			return ComponentPower
		case strings.Contains(key, "fan"):
			return ComponentFan
		case strings.Contains(key, "thermal"), strings.Contains(key, "temperature"), strings.Contains(key, "temp"):
			return ComponentTemperature
		case strings.Contains(key, "firmware"), strings.Contains(key, "software"), strings.Contains(key, "version"):
			return ComponentFirmware
		case strings.Contains(key, "volume"), strings.Contains(key, "pool"), strings.Contains(key, "aggregate"), strings.Contains(key, "storage"), strings.Contains(key, "raid"), strings.Contains(key, "drive"), strings.Contains(key, "disk"):
			if strings.Contains(key, "volume") {
				return ComponentVolume
			}
			if strings.Contains(key, "disk") || strings.Contains(key, "drive") {
				return ComponentDisk
			}
			return ComponentStorage
		case strings.Contains(key, "port"), strings.Contains(key, "interface"):
			return ComponentPort
		case strings.Contains(key, "networkadapter"), strings.Contains(key, "network_adapters"):
			return ComponentController
		case strings.Contains(key, "fabric"):
			return ComponentFabric
		case strings.Contains(key, "controller"), strings.Contains(key, "node"), strings.Contains(key, "switch"):
			return ComponentController
		case strings.Contains(key, "environment"), strings.Contains(key, "chassis"):
			return ComponentEnvironment
		}
	}
	return ComponentOther
}

func documentIdentity(object map[string]any, document *parsedDocument) {
	if document.Vendor == "" {
		document.Vendor = stringValue(object, "Manufacturer", "manufacturer", "Vendor", "vendor", "vendorName")
	}
	if document.Model == "" {
		document.Model = stringValue(object, "Model", "model", "ProductName", "productName", "product_name", "system_name")
	}
	if document.Platform == "" {
		document.Platform = stringValue(object, "Platform", "platform", "Product", "product", "Family", "family")
	}
	for _, pair := range [][2]string{
		{"asset_id", "AssetTag"},
		{"asset_id", "AssetId"},
		{"asset_id", "AssetIdentifier"},
		{"asset_id", "asset_id"},
		{"serial", "SerialNumber"},
		{"part_number", "PartNumber"},
		{"firmware", "FirmwareVersion"},
		{"version", "Version"},
		{"serial", "serialNumber"},
		{"firmware", "firmware"},
	} {
		if value := stringValue(object, pair[1]); value != "" {
			document.Inventory[pair[0]] = value
		}
	}
}

func walkDocument(value any, path []string, document *parsedDocument, limits Limits, source string) {
	switch typed := value.(type) {
	case []any:
		count := len(typed)
		if count > limits.MaxItems {
			count = limits.MaxItems
			document.Truncated = true
		}
		for i := 0; i < count; i++ {
			walkDocument(typed[i], path, document, limits, source)
		}
	case map[string]any:
		documentIdentity(typed, document)
		status, missing := componentStatus(typed)
		voltage := redfishVoltageStatus(typed, path)
		if voltage == StatusWarning || voltage == StatusCritical {
			status = WorstStatus(status, voltage)
		}
		if voltage == StatusOK && status == StatusUnknown && stringValue(objectValue(typed, "Status", "status"), "Health", "health", "HealthRollup", "healthRollup") == "" && stringValue(typed, "Health", "health", "HealthRollup", "healthRollup") == "" {
			status = StatusOK
		}
		name := stringValue(typed, "Name", "name", "Id", "id", "key", "serialNumber", "wwn")
		portNumber := stringValue(typed, "PortNumber")
		if portNumber == "" {
			portNumber = stringValue(objectValue(objectValue(typed, "Oem", "oem"), "Hpe", "Hp"), "PortNumber")
		}
		if name == "" && portNumber != "" {
			name = "Port " + portNumber
		}
		if name == "" {
			name = stringValue(typed, "MACAddress", "MacAddress", "WWPN")
		}
		if name == "" && len(path) > 0 && (status != StatusUnknown || objectValue(typed, "Status", "status") != nil) {
			name = strings.Join(path, ".")
		}
		link := stringValue(typed, "LinkStatus", "linkStatus", "link_status", "LinkState", "link-state")
		healthMember := len(path) > 0 && (classifyKind(path[len(path)-1:]) != ComponentOther || path[len(path)-1] == "Members")
		identityOnlyFC := len(path) > 0 && strings.EqualFold(path[len(path)-1], "FcPorts") && status == StatusUnknown && !missing && link == "" && objectValue(typed, "Status", "status", "health", "Health") == nil
		watchdogConfiguration := len(path) > 0 && strings.EqualFold(path[len(path)-1], "HostWatchdogTimer") && status == StatusUnknown && !missing && link == "" && !hasExplicitHealth(typed)
		if !identityOnlyFC && !watchdogConfiguration && name != "" && (status != StatusUnknown || missing || link != "" || healthMember || objectValue(typed, "Status", "status", "health", "Health") != nil) {
			kind := classifyKind(path)
			if kind == ComponentOther {
				kind = classifyKind(strings.Split(source, "/"))
			}
			if link != "" {
				kind = ComponentPort
			}
			if strings.EqualFold(stringValue(typed, "ReadingType"), "Voltage") || (len(path) > 0 && strings.EqualFold(path[len(path)-1], "Voltages")) {
				kind = ComponentEnvironment
			}
			if (len(path) > 0 && strings.EqualFold(path[len(path)-1], "PowerControl")) || (len(path) == 0 && (strings.HasSuffix(strings.ToLower(strings.TrimSuffix(source, "/")), "/powersubsystem") || (strings.HasSuffix(strings.ToLower(strings.TrimSuffix(source, "/")), "/power") && strings.EqualFold(name, "power")))) {
				kind = ComponentOther
			}
			id := stringValue(typed, "@odata.id", "MACAddress", "MacAddress", "WWPN", "id", "Id", "wwn")
			originalID := id
			if originalID == "" {
				originalID = strings.Join(path, "/") + "/" + name
			}
			if !strings.HasPrefix(originalID, "/redfish/") && !strings.HasPrefix(originalID, "mac:") {
				originalID = source + "/" + originalID
			}
			originalID = strings.TrimSuffix(originalID, "/")
			if kind == ComponentPort {
				if mac := stringValue(typed, "MACAddress", "MacAddress"); mac != "" {
					id = "mac:" + strings.ToLower(mac)
				} else if mac := lenovoPhysicalPortMAC(typed); mac != "" {
					id = "mac:" + mac
				}
			}
			if kind == ComponentPower && ((len(path) > 0 && strings.EqualFold(path[len(path)-1], "PowerSupplies")) || strings.Contains(strings.ToLower(source), "/powersupplies/")) {
				serial := strings.TrimSpace(stringValue(typed, "SerialNumber", "serial_number"))
				location := objectValue(objectValue(typed, "Location"), "PartLocation")
				slot, slotOK := boundedNonnegativeNumber(location["LocationOrdinalValue"])
				if serial != "" && strings.Trim(serial, "0- ") != "" && !strings.EqualFold(serial, "unknown") && !strings.EqualFold(serial, "n/a") && slotOK {
					digest := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", serial, slot)))
					id = fmt.Sprintf("psu:%x", digest[:12])
				}
			}
			if id == "" {
				id = strings.Join(path, "/") + "/" + name
			}
			if !strings.HasPrefix(id, "/redfish/") && !strings.HasPrefix(id, "mac:") && !strings.HasPrefix(id, "psu:") {
				id = source + "/" + id
			} else {
				id = strings.TrimSuffix(id, "/")
			}
			component := ComponentHealth{
				ID: id, Name: name, Kind: kind, Status: status, LinkStatus: link,
				State:   stringValue(typed, "State", "state", "status"),
				Details: stringValue(typed, "Description", "description", "Message", "message", "detail", "reason"),
				Source:  source, Missing: missing, Supported: !missing,
			}
			if document.Platform == "iLO Redfish" && strings.Contains(strings.ToLower(source), "/basenetworkadapters/") && (kind == ComponentPort || kind == ComponentController) && component.Status == StatusUnknown && !hasNonNullHealth(typed) {
				component.HealthUnreported = true
			}
			if kind == ComponentPort && component.Status == StatusUnknown && !hasExplicitHealth(typed) && (strings.EqualFold(link, "LinkUp") || strings.EqualFold(link, "LinkDown") || strings.EqualFold(link, "Up") || strings.EqualFold(link, "Down")) {
				component.Informational = true
			}
			// XCC can advertise disabled, untyped sensor placeholders with no
			// reading and no health. They describe neither an installed part nor
			// a health check; explicit health always takes precedence.
			if document.Platform == "XCC Redfish" && strings.HasPrefix(stringValue(typed, "@odata.type"), "#Sensor.") && component.Status == StatusUnknown && !hasNonNullHealth(typed) && strings.EqualFold(stringValue(objectValue(typed, "Status"), "State"), "Disabled") && typed["Reading"] == nil && typed["ReadingType"] == nil {
				component.Informational = true
			}
			if document.Platform == "XCC Redfish" && kind == ComponentEnvironment && component.Status == StatusUnknown && !hasNonNullHealth(typed) && strings.EqualFold(stringValue(objectValue(typed, "Status"), "State"), "Enabled") {
				reading := typed["Reading"]
				isVoltage := strings.EqualFold(stringValue(typed, "ReadingType"), "Voltage")
				if len(path) > 0 && strings.EqualFold(path[len(path)-1], "Voltages") {
					isVoltage = true
					reading = typed["ReadingVolts"]
				}
				if _, valid := redfishNumber(reading); isVoltage && valid {
					component.Informational = true
				}
			}
			if kind == ComponentPort && strings.HasPrefix(id, "mac:") && originalID != id {
				component.Aliases = []string{originalID}
			}
			if component.State == "" {
				health := objectValue(typed, "Status", "status")
				component.State = strings.TrimSpace(strings.Join([]string{stringValue(health, "Health", "health"), stringValue(health, "HealthRollup", "healthRollup"), stringValue(health, "State", "state")}, " "))
			}
			if missing {
				component.Optional = true
			}
			document.Components = append(document.Components, component)
		}
		if firmwareVersion := stringValue(typed, "FirmwareVersion", "firmwareVersion", "firmware_version"); firmwareVersion != "" {
			firmwareName := name
			if firmwareName == "" {
				firmwareName = "firmware"
			}
			document.Firmware = append(document.Firmware, FirmwareRecord{Name: firmwareName, Version: firmwareVersion, Status: status, Source: source})
		}
		for key, child := range typed {
			if strings.HasPrefix(key, "@") { // OData metadata is not a component.
				continue
			}
			if key == "Status" || key == "status" || key == "Links" || key == "_links" {
				continue
			}
			if key == "PowerDetail" && strings.HasPrefix(stringValue(typed, "@odata.type"), "#HpePowerMeter.") && hpePowerHistoryOnly(child) {
				continue
			}
			walkDocument(child, append(path, key), document, limits, source)
		}
	case string:
		lower := strings.ToLower(strings.TrimSpace(typed))
		if strings.Contains(lower, "unsupported") || strings.Contains(lower, "not supported") || strings.Contains(lower, "legacy-only") {
			addUniqueString(&document.Unsupported, strings.Join(path, "."))
		}
	}
}

// Lenovo exposes the same physical port through Ports and NetworkPorts.
// Its OEM physical MAC is stable across those representations.
func lenovoPhysicalPortMAC(object map[string]any) string {
	lenovo := objectValue(objectValue(object, "Oem", "oem"), "Lenovo")
	value := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(stringValue(lenovo, "PhysicalPortMacAddress"), ":", ""), "-", ""))
	if len(value) != 12 {
		return ""
	}
	if value == "000000000000" || value == "ffffffffffff" {
		return ""
	}
	for _, ch := range value {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return ""
		}
	}
	parts := make([]string, 0, 6)
	for i := 0; i < 12; i += 2 {
		parts = append(parts, value[i:i+2])
	}
	return strings.Join(parts, ":")
}

func hasExplicitHealth(object map[string]any) bool {
	for key, value := range object {
		if strings.EqualFold(key, "health") || strings.EqualFold(key, "healthrollup") {
			return true
		}
		if strings.EqualFold(key, "status") {
			if nested, ok := value.(map[string]any); ok {
				for child := range nested {
					if strings.EqualFold(child, "health") || strings.EqualFold(child, "healthrollup") {
						return true
					}
				}
			}
		}
	}
	return false
}

func hasNonNullHealth(object map[string]any) bool {
	for key, value := range object {
		if (strings.EqualFold(key, "health") || strings.EqualFold(key, "healthrollup")) && value != nil {
			return true
		}
		if strings.EqualFold(key, "status") {
			if nested, ok := value.(map[string]any); ok && hasNonNullHealth(nested) {
				return true
			}
		}
	}
	return false
}

// This OEM array contains historical numeric measurements, not health
// resources. Unknown fields are retained for ordinary bounded parsing.
func hpePowerHistoryOnly(value any) bool {
	items, ok := value.([]any)
	if !ok {
		return false
	}
	allowed := map[string]bool{}
	for _, key := range strings.Fields("AmbTemp Average Cap CpuAvgFreq CpuCapLim CpuMax CpuPwrSavLim CpuUtil CpuWatts DimmWatts GpuWatts Minimum Peak PrMode PunCap Time UnachCap") {
		allowed[key] = true
	}
	for _, item := range items {
		row, ok := item.(map[string]any)
		if !ok {
			return false
		}
		for key := range row {
			if !allowed[key] {
				return false
			}
		}
	}
	return true
}

func parseGenericDocument(data []byte, maxBytes int, source string, vendorHint string, platformHint string, maxItems ...int) (parsedDocument, error) {
	object, err := decodeObject(data, maxBytes)
	if err != nil {
		return parsedDocument{}, err
	}
	return parseGenericObject(object, source, vendorHint, platformHint, maxItems...)
}

func parseGenericObject(object map[string]any, source string, vendorHint string, platformHint string, maxItems ...int) (parsedDocument, error) {
	document := newParsedDocument()
	document.Vendor = vendorHint
	document.Platform = platformHint
	documentIdentity(object, &document)
	itemLimit := DefaultMaxItems
	if len(maxItems) > 0 && maxItems[0] > 0 {
		itemLimit = maxItems[0]
	}
	walkDocument(object, nil, &document, Limits{MaxItems: itemLimit}.normalized(), source)
	if len(document.Components) == 0 && document.Vendor == "" && document.Model == "" && len(document.Inventory) == 0 {
		return parsedDocument{}, ErrMalformed
	}
	document.HasNext = nextPage(object)
	return document, nil
}
