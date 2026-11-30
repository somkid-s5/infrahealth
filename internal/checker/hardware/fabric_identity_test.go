package hardware

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestFabricTemperatureRowsAreNotPorts(t *testing.T) {
	document, err := parseFabricSSHDocument("Sensor ID Slot Sensor State Centigrade Fahrenheit\n1 1 Ok 31 88\n2 1 Ok 32 90\n", CommandTempShow)
	if err != nil {
		t.Fatal(err)
	}
	ports, temperatures := 0, 0
	for _, c := range document.Components {
		if c.Kind == ComponentPort {
			ports++
		}
		if c.Kind == ComponentTemperature {
			temperatures++
		}
	}
	if ports != 0 || temperatures != 2 {
		t.Fatalf("tempshow: got %d ports and %d temperature sensors; want 0 ports and 2 sensors", ports, temperatures)
	}
}

func TestFabricTemperatureWhitespaceLayoutReadsStateInsteadOfDegrees(t *testing.T) {
	doc, err := parseFabricSSHDocument("Sensor State Centigrade Fahrenheit\n ID\n1 Ok 26 78\n2 Ok 27 80\n", CommandTempShow)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range doc.Components {
		if c.Kind != ComponentTemperature || c.Status != StatusOK {
			t.Fatalf("temperature row misread: %#v", c)
		}
	}
}

func TestFabricTemperatureWhitespaceLayoutPreservesWarnings(t *testing.T) {
	doc, err := parseFabricSSHDocument("Sensor State Centigrade Fahrenheit\n ID\n1 Ok 26 78\n2 Failed 40 104\n", CommandTempShow)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Components) != 2 || doc.Components[1].Status == StatusOK || doc.Components[1].Status == StatusUnknown {
		t.Fatalf("temperature fault was not preserved: %#v", doc.Components)
	}
}

func TestFabricCommandContextAndInventoryFailuresRemainExplicit(t *testing.T) {
	if _, err := parseFabricSSHDocument("1 1 Ok 31 88\n", CommandFanShow); err == nil {
		t.Fatal("unrecognized numeric fan data was accepted as another component kind")
	}
	first, err := parseFabricSSHDocument("Fan 1 is Ok, speed is 6900 RPM\n", CommandFanShow)
	if err != nil {
		t.Fatal(err)
	}
	second, err := parseFabricSSHDocument("Fan 1 is Ok, speed is 7200 RPM\n", CommandFanShow)
	if err != nil {
		t.Fatal(err)
	}
	if first.Components[0].ID != second.Components[0].ID {
		t.Fatal("RPM changed physical fan identity")
	}
	doc, err := parseFabricSSHDocument("Firmware: Fabric OS v9.1.1a\nStatus: Failed\n", CommandFirmwareShow)
	if err != nil {
		t.Fatal(err)
	}
	result := HardwareResult{}
	result.mergeDocument(doc)
	result.finalize(time.Time{})
	if result.Status != StatusCritical {
		t.Fatalf("firmware failure hidden by inventory handling: %s", result.Status)
	}
	if !doc.Firmware[0].Status.Valid() {
		t.Fatal("invalid firmware health enum")
	}
}

func TestFabricSwitchCountsAllPhysicalPortsIncludingNoLight(t *testing.T) {
	var output strings.Builder
	output.WriteString("switchName: SAN\nswitchState: Online\nIndex Port Address Media Speed State Proto\n")
	for index := 0; index < 24; index++ {
		state := "No_Light"
		if index >= 1 && index <= 8 {
			state = "Online"
		}
		fmt.Fprintf(&output, "%d %d %06x id N32 %s FC\n", index, index, index, state)
	}
	document, err := parseFabricSSHDocument(output.String(), CommandSwitchShow)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	ports := 0
	for _, c := range document.Components {
		if c.Kind == ComponentPort {
			ports++
			ids[c.ID] = true
		}
	}
	if ports != 24 || len(ids) != 24 {
		t.Fatalf("switchshow: got %d port rows / %d identities; want 24 / 24", ports, len(ids))
	}
}

type commandFixtureSSH struct{ outputs map[FabricSSHCommand]string }

func (p *commandFixtureSSH) Fingerprint(context.Context) (string, error) {
	return "sha256:fixture-key", nil
}
func (p *commandFixtureSSH) RunFabricCommand(_ context.Context, command FabricSSHCommand) (string, error) {
	return p.outputs[command], nil
}

func TestFabricRecorded24PortLayoutHasEightConnectedAndNineTemperatureSensors(t *testing.T) {
	target := validTarget(PlatformFabricOS, ProtocolSSH)
	target.SSH.AcceptUnknownHostKeys = true
	port := &commandFixtureSSH{outputs: map[FabricSSHCommand]string{
		CommandSwitchShow:   string(readFixture(t, "fabric_switch_24.txt")),
		CommandTempShow:     string(readFixture(t, "fabric_temperature_9.txt")),
		CommandFanShow:      "Fan 1 is Ok, speed is 6900 RPM\nFan 2 is Ok, speed is 7000 RPM\nFan 3 is Ok, speed is 7100 RPM\nFan 4 is Ok, speed is 7200 RPM\n",
		CommandPowerShow:    "Power Supply #1 is OK\n",
		CommandChassisShow:  "Chassis Name: SAN-FIXTURE\n",
		CommandFirmwareShow: "FOS v9.1.1a\n",
		CommandMapsHealth:   "Current Switch Policy Status: HEALTHY\n",
	}}
	r := NewFabricOSAdapter(target, nil, port).Check(context.Background())
	counts := map[ComponentKind]int{}
	connected, disconnected := 0, 0
	names := map[string]bool{}
	for _, c := range r.Components {
		counts[c.Kind]++
		if c.Kind == ComponentPort {
			names[c.Name] = true
			if c.LinkStatus == "LinkUp" {
				connected++
			}
			if c.LinkStatus == "LinkDown" {
				disconnected++
			}
		}
	}
	if counts[ComponentPort] != 24 || len(names) != 24 || connected != 8 || disconnected != 16 {
		t.Fatalf("ports=%d unique=%d connected=%d disconnected=%d", counts[ComponentPort], len(names), connected, disconnected)
	}
	if counts[ComponentTemperature] != 9 || counts[ComponentFan] != 4 || counts[ComponentPower] != 1 {
		t.Fatalf("wrong command categories: %v", counts)
	}
	if r.Partial {
		t.Fatalf("complete fixture unexpectedly partial: %v", r.Findings)
	}
	// Disconnected or unlicensed ports are inventory, not failed hardware.
	if r.Status != StatusOK {
		t.Fatalf("got %s want OK for disconnected ports without a hardware fault", r.Status)
	}
}

func TestFabricModularSlotsKeepGlobalIdentityAndPhysicalPortLabels(t *testing.T) {
	output := "Index Slot Port Address Media Speed State Proto\n0 1 0 010000 id N32 Online FC\n24 2 0 011800 -- N32 No_Module FC\n"
	doc, err := parseFabricSSHDocument(output, CommandSwitchShow)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Components) != 2 || doc.Components[0].ID == doc.Components[1].ID || doc.Components[0].Name != "Port 1/0" || doc.Components[1].Name != "Port 2/0" {
		t.Fatalf("slot identities or labels lost: %#v", doc.Components)
	}
}
