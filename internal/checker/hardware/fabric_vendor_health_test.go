package hardware

import (
	"context"
	"testing"
)

func TestFabricVendorHealthUsesOnlyCurrentSwitchStatus(t *testing.T) {
	for _, tc := range []struct {
		text  string
		want  HealthStatus
		valid bool
	}{
		{"2 Switch Health Report:\n Current Switch Policy Status: HEALTHY\n Historical Critical Events: 20\n", StatusOK, true},
		{"Current Switch Policy Status: MARGINAL\n", StatusWarning, true},
		{"Current Switch Policy Status: CRITICAL\n", StatusCritical, true},
		{"SwitchState: DOWN\n", StatusCritical, true},
		{"The overall switch status is HEALTHY/OK\n", StatusOK, true},
		{"Historical status: HEALTHY\n", StatusUnknown, false},
		{"Current Switch Policy Status: UNKNOWN_VENDOR_STATE\n", StatusUnknown, false},
	} {
		status, ok := parseFabricVendorHealth(tc.text)
		if status != tc.want || ok != tc.valid {
			t.Errorf("%q got %s %v", tc.text, status, ok)
		}
	}
}

func TestFabricHealthFallbackAndMissingReport(t *testing.T) {
	target := validTarget(PlatformFabricOS, ProtocolSSH)
	target.SSH.AcceptUnknownHostKeys = true
	p := &commandFixtureSSH{outputs: map[FabricSSHCommand]string{
		CommandSwitchShow: "switchState: Online\nIndex Port Address Media Speed State Proto\n0 0 010000 id N32 Online FC\n",
		CommandFanShow:    "Fan 1 is Ok\n", CommandPowerShow: "Power Supply #1 is OK\n", CommandTempShow: "Temperature 1: OK\n", CommandChassisShow: "Chassis Name: fixture\n", CommandFirmwareShow: "FOS v9.1\n",
		CommandMapsHealth: "MAPS disabled\n", CommandSwitchHealth: "SwitchState: MARGINAL\n",
	}}
	r := NewFabricOSAdapter(target, nil, p).Check(context.Background())
	if r.Status != StatusWarning || r.DeviceHealth == nil || r.DeviceHealth.Source != "ssh:switchstatusshow" {
		t.Fatalf("fallback warning not used: %s %v", r.Status, r.Findings)
	}
	p.outputs[CommandSwitchHealth] = "not available"
	r = NewFabricOSAdapter(target, nil, p).Check(context.Background())
	if r.Status != StatusUnknown || !r.Partial {
		t.Fatalf("missing report treated as healthy: %s partial=%v", r.Status, r.Partial)
	}
	p.outputs[CommandSwitchShow] = "switchState: Online\nIndex Port Address Media Speed State Proto\n0 0 010000 id N32 Laser_Flt FC (Ports on Demand license not assigned or reserved yet)\n"
	p.outputs[CommandMapsHealth] = "Current Switch Policy Status: HEALTHY"
	r = NewFabricOSAdapter(target, nil, p).Check(context.Background())
	if r.Status != StatusOK || r.DeviceHealth == nil || !hasComponentStatus(r, "ssh:switchshow/Port 0", StatusCritical) {
		t.Fatalf("MAPS did not decide the overall result independently of the port: %+v", r)
	}
}
