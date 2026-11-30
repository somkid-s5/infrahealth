package hardware

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var fabricNamedPort = regexp.MustCompile(`(?i)^port\s+([0-9]+(?:/[0-9]+)?)\s*[:=]\s*(\S+)`)
var fabricNamedFan = regexp.MustCompile(`(?i)^fan\s*#?\s*([0-9]+)\b`)
var fabricNamedPower = regexp.MustCompile(`(?i)^(?:power\s+supply|ps)\s*#?\s*([0-9]+)\b`)
var fabricNamedTemperature = regexp.MustCompile(`(?i)^temperature\s*#?\s*([0-9]+)\b`)

func parseFabricSSHDocument(output string, command FabricSSHCommand) (parsedDocument, error) {
	if strings.TrimSpace(output) == "" {
		return parsedDocument{}, ErrMalformed
	}
	document := newParsedDocument()
	document.Vendor = "Brocade"
	document.Platform = "Fabric OS"
	source := "ssh:" + command.CommandText()
	document.Evidence = append(document.Evidence, Evidence{Key: "command", Value: command.CommandText(), Source: "ssh"})
	if command == CommandChassisShow || command == CommandFirmwareShow {
		return parseFabricInventory(output, command, document)
	}
	var portHeader []string
	sensorStateColumn := 2
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		fields := strings.Fields(line)
		if command == CommandSwitchShow {
			if len(fields) > 2 && strings.EqualFold(fields[0], "Index") && strings.Contains(lower, "state") {
				portHeader = fields
				continue
			}
			if match := fabricNamedPort.FindStringSubmatch(line); match != nil {
				document.Components = append(document.Components, fabricPortComponent(match[1], "", match[1], match[2], line))
				continue
			}
			if len(fields) > 0 {
				if _, err := strconv.Atoi(fields[0]); err == nil {
					index, slot, port, state, ok := fabricSwitchColumns(fields, portHeader)
					if !ok {
						document.Components = append(document.Components, ComponentHealth{ID: source + "/unreadable/" + fields[0], Name: "Unreadable switch port row", Kind: ComponentOther, Status: StatusUnknown, Source: source, Supported: true})
						continue
					}
					document.Components = append(document.Components, fabricPortComponent(index, slot, port, state, line))
					continue
				}
			}
			if strings.HasPrefix(lower, "switchstate:") {
				value := strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
				stateWords := strings.Fields(value)
				if len(stateWords) == 0 {
					stateWords = []string{"Unknown"}
				}
				document.Components = append(document.Components, ComponentHealth{ID: source + "/switch", Name: "Switch", Kind: ComponentOverall, Status: healthFromValues(stateWords[0]), State: value, Source: source, Supported: true})
			}
			continue
		}
		if command == CommandTempShow {
			if strings.Contains(lower, "sensor") && strings.Contains(lower, "state") && strings.Contains(line, "|") {
				for i, column := range strings.Split(line, "|") {
					if strings.EqualFold(strings.TrimSpace(column), "State") {
						sensorStateColumn = i
					}
				}
				continue
			}
			if match := fabricNamedTemperature.FindStringSubmatch(line); match != nil {
				document.Components = append(document.Components, fabricSensorComponent(source, ComponentTemperature, "Temperature "+match[1], match[1], line))
				continue
			}
			columns := fields
			stateColumn := sensorStateColumn
			if strings.Contains(line, "|") {
				columns = strings.Split(line, "|")
				for i := range columns {
					columns[i] = strings.TrimSpace(columns[i])
				}
			} else if len(columns) > 1 {
				// Older Fabric OS emits ID, State, Celsius, Fahrenheit without
				// a sensor-index column; newer versions include that column.
				if _, err := strconv.Atoi(columns[1]); err != nil {
					stateColumn = 1
				} else {
					stateColumn = 2
				}
			}
			if len(columns) == 0 {
				continue
			}
			if _, err := strconv.Atoi(columns[0]); err != nil {
				continue
			}
			if len(columns) <= stateColumn {
				return parsedDocument{}, ErrMalformed
			}
			id := columns[0]
			state := columns[stateColumn]
			document.Components = append(document.Components, ComponentHealth{ID: source + "/Sensor " + id, Name: "Sensor " + id, Kind: ComponentTemperature, Status: healthFromValues(state), State: state, Source: source, Supported: true})
			continue
		}
		if command == CommandFanShow {
			if match := fabricNamedFan.FindStringSubmatch(line); match != nil {
				document.Components = append(document.Components, fabricSensorComponent(source, ComponentFan, "Fan "+match[1], match[1], line))
			}
			continue
		}
		if command == CommandPowerShow {
			if match := fabricNamedPower.FindStringSubmatch(line); match != nil {
				document.Components = append(document.Components, fabricSensorComponent(source, ComponentPower, "Power Supply "+match[1], match[1], line))
			}
		}
	}
	if len(document.Components) == 0 {
		return parsedDocument{}, ErrMalformed
	}
	if fabricSSHOutputHasError(output) {
		document.Components = append(document.Components, ComponentHealth{ID: source + "/incomplete", Name: "Incomplete command output", Status: StatusUnknown, Source: source, Supported: true})
	}
	return document, nil
}

func fabricSwitchColumns(fields, header []string) (index, slot, port, state string, ok bool) {
	if len(header) == 0 {
		return
	}
	for column, name := range header {
		if column >= len(fields) {
			return "", "", "", "", false
		}
		switch strings.ToLower(name) {
		case "index":
			index = fields[column]
		case "slot":
			slot = fields[column]
		case "port":
			port = fields[column]
		case "state":
			state = fields[column]
		}
	}
	if _, err := strconv.Atoi(index); err != nil {
		return "", "", "", "", false
	}
	if _, err := strconv.Atoi(port); err != nil {
		return "", "", "", "", false
	}
	return index, slot, port, state, state != ""
}

func fabricPortComponent(index, slot, port, state, details string) ComponentHealth {
	name := "Port " + port
	if slot != "" {
		name = "Port " + slot + "/" + port
	}
	component := ComponentHealth{ID: "ssh:switchshow/Port " + index, Name: name, Kind: ComponentPort, State: state, Details: details, Source: "ssh:switchshow", Supported: true, Status: StatusUnknown, LinkStatus: "Unknown"}
	switch strings.ToLower(strings.ReplaceAll(state, "_", "")) {
	case "online", "up":
		component.Status = StatusOK
		component.LinkStatus = "LinkUp"
	case "nolight", "nomodule", "nosync", "nosigdet", "offline", "disabled", "down", "nolink":
		component.Status = StatusOK
		component.LinkStatus = "LinkDown"
	case "faulty", "fault", "failed", "error", "laserflt", "portflt":
		component.Status = StatusCritical
	}
	return component
}

func fabricSensorComponent(source string, kind ComponentKind, name, id, line string) ComponentHealth {
	words := fabricStatusWord.FindAllString(line, -1)
	return ComponentHealth{ID: source + "/" + id, Name: name, Kind: kind, Status: healthFromValues(words...), State: strings.Join(words, " "), Details: line, Source: source, Supported: true}
}

func parseFabricInventory(output string, command FabricSSHCommand, document parsedDocument) (parsedDocument, error) {
	if fabricSSHOutputHasError(output) {
		return parsedDocument{}, ErrMalformed
	}
	source := "ssh:" + command.CommandText()
	inventoryHealth := healthFromValues(fabricStatusWord.FindAllString(output, -1)...)
	componentHealth := StatusOK
	if inventoryHealth == StatusWarning || inventoryHealth == StatusCritical {
		componentHealth = inventoryHealth
	}
	if command == CommandChassisShow {
		if !strings.Contains(strings.ToLower(output), "chassis") && !strings.Contains(strings.ToLower(output), "wwn") {
			return parsedDocument{}, ErrMalformed
		}
		document.Components = append(document.Components, ComponentHealth{ID: "chassis-inventory", Name: "Chassis inventory", Kind: ComponentEnvironment, Status: componentHealth, State: "collected", Source: source, Supported: true})
		return document, nil
	}
	for _, line := range strings.Split(output, "\n") {
		lower := strings.ToLower(strings.TrimSpace(line))
		if strings.Contains(lower, "firmware") || strings.Contains(lower, "fabric os") || strings.HasPrefix(lower, "fos ") {
			if version := firstVersion(line); version != "" {
				document.Inventory["firmware"] = version
				document.Firmware = append(document.Firmware, FirmwareRecord{Name: "Fabric OS", Version: version, Status: inventoryHealth, Source: source})
			}
		}
	}
	if len(document.Firmware) == 0 {
		return parsedDocument{}, fmt.Errorf("%w: firmware inventory unavailable", ErrMalformed)
	}
	document.Components = append(document.Components, ComponentHealth{ID: "firmware-inventory", Name: "Firmware inventory", Kind: ComponentFirmware, Status: componentHealth, State: "collected", Source: source, Supported: true})
	return document, nil
}
