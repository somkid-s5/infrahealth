package hardware

import "strings"

func requiredCoverage(platform Platform, protocol Protocol) []Coverage {
	var ids []string
	switch platform {
	case PlatformRedfish, PlatformHPEiLO, PlatformLenovoXCC:
		ids = []string{"system", "processors", "memory", "power", "thermal", "storage", "network"}
	case PlatformONTAP:
		ids = []string{"cluster", "nodes", "volumes", "disks"}
	case PlatformLenovoDE:
		ids = []string{"systems", "controllers", "drives", "power", "fans", "temperature", "memory", "ports"}
	case PlatformLenovoThinkSystem:
		ids = []string{"systems", "system-health", "controllers", "drives", "pools", "volumes"}
	case PlatformPrimera, PlatformThreePAR:
		ids = []string{"system", "disks", "cpgs", "hardware", "ports", "volumes"}
	case PlatformOracleILOM:
		ids = []string{"system", "processors", "memory", "power", "fans", "temperatures", "storage"}
	case PlatformFabricOS:
		if protocol == ProtocolSSH {
			ids = append(ids, "ports", "switch-health")
			for _, command := range ReviewedFabricSSHCommands() {
				if command != CommandChassisShow && command != CommandFirmwareShow {
					ids = append(ids, command.CommandText())
				}
			}
		} else {
			ids = []string{"switch", "fabric", "ports", "chassis", "environment"}
		}
	}
	checks := make([]Coverage, 0, len(ids))
	for _, id := range ids {
		checks = append(checks, Coverage{ID: id, Status: StatusUnknown, Reason: "Required health evidence was not collected"})
	}
	return checks
}

func legacyPayloadTruncated(value any, limit int) bool {
	remaining := limit
	return legacyPayloadExceeds(value, &remaining)
}

func legacyPayloadExceeds(value any, remaining *int) bool {
	*remaining--
	if *remaining < 0 {
		return true
	}
	switch v := value.(type) {
	case []any:
		for _, child := range v {
			if legacyPayloadExceeds(child, remaining) {
				return true
			}
		}
	case map[string]any:
		if nextPage(v) {
			return true
		}
		for _, child := range v {
			if legacyPayloadExceeds(child, remaining) {
				return true
			}
		}
	}
	return false
}

func (r *HardwareResult) cover(id string, valid bool, source string) {
	for i := range r.Coverage {
		if r.Coverage[i].ID != id {
			continue
		}
		r.Coverage[i].Source = source
		if valid {
			r.Coverage[i].Status = StatusOK
			r.Coverage[i].Reason = ""
		} else {
			r.Coverage[i].Status = StatusUnknown
			r.Coverage[i].Reason = "Response has no complete recognizable health evidence"
		}
		return
	}
}

func healthEvidence(components []ComponentHealth) bool {
	seen := false
	for _, c := range components {
		if c.Informational {
			continue
		}
		if c.Kind == ComponentFirmware || c.State == "collected" {
			continue
		}
		if c.Missing && c.Optional {
			seen = true
			continue
		}
		if c.Status == StatusUnknown {
			return false
		}
		seen = true
	}
	return seen
}

func (r *HardwareResult) applyPortPolicy(ids []string) {
	for i := range r.Components {
		c := &r.Components[i]
		if c.Kind != ComponentPort {
			continue
		}
		for _, id := range ids {
			matches := id == c.ID
			for _, alias := range c.Aliases {
				if id == alias {
					matches = true
				}
			}
			if matches {
				c.Unused = true
				break
			}
		}
		link := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(c.LinkStatus), " ", ""))
		if link != "" && link != "linkdown" && link != "down" && link != "offline" && link != "nolink" && link != "linkup" && link != "up" && link != "online" {
			c.Status = WorstStatus(c.Status, StatusUnknown)
		}
		// Link connectivity is displayed separately. A disconnected port alone
		// does not establish a hardware fault; preserve the device's health.
	}
}

func linkIsDown(value string) bool {
	switch strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), " ", "")) {
	case "linkdown", "down", "offline", "nolink":
		return true
	default:
		return false
	}
}
