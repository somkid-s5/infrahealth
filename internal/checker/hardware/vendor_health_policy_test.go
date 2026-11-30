package hardware

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestDisconnectedPortIsNotAnAutomaticHardwareFault(t *testing.T) {
	for _, tc := range []struct {
		name   string
		health HealthStatus
		want   HealthStatus
	}{
		{"healthy disconnected port", StatusOK, StatusOK},
		{"device reports warning", StatusWarning, StatusWarning},
		{"device reports critical", StatusCritical, StatusCritical},
		{"device health unavailable", StatusUnknown, StatusUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := HardwareResult{Components: []ComponentHealth{{ID: "port-1", Name: "Port 1", Kind: ComponentPort, Status: tc.health, LinkStatus: "LinkDown", Supported: true}}}
			r.finalize(time.Time{})
			if r.Status != tc.want || r.Components[0].LinkStatus != "LinkDown" {
				t.Fatalf("status=%s port=%+v, want %s with link retained", r.Status, r.Components[0], tc.want)
			}
		})
	}
}

func TestRedfishPortConnectivityIsInventoryNotMissingHealth(t *testing.T) {
	p := completeResourceFixture()
	id := "/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts/2"
	p.resources[id] = fmt.Sprintf(`{"@odata.id":%q,"Name":"Port 2","LinkStatus":"LinkDown"}`, id)
	r := NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusOK || r.Partial {
		t.Fatalf("port connectivity made healthy adapter incomplete: status=%s partial=%v findings=%v", r.Status, r.Partial, r.Findings)
	}
	for _, c := range r.Components {
		if c.ID == id && c.LinkStatus == "LinkDown" && c.Status == StatusUnknown {
			return
		}
	}
	t.Fatalf("port connectivity or unknown individual health was lost: %+v", r.Components)
}

func TestXCCDisabledUnclassifiedSensorIsNotHardwareHealth(t *testing.T) {
	p := completeResourceFixture()
	chassis := "/redfish/v1/Chassis/rack-B"
	p.resources[chassis] = fmt.Sprintf(`{"Name":"Chassis","Status":{"Health":"OK"},"Power":{"@odata.id":%q},"Thermal":{"@odata.id":%q},"NetworkAdapters":{"@odata.id":%q},"Sensors":{"@odata.id":%q}}`, chassis+"/Power", chassis+"/Thermal", chassis+"/NetworkAdapters", chassis+"/Sensors")
	p.resources[chassis+"/Sensors"] = fmt.Sprintf(`{"Members":[{"@odata.id":%q}],"Members@odata.count":1}`, chassis+"/Sensors/61L0")
	p.resources[chassis+"/Sensors/61L0"] = `{"@odata.type":"#Sensor.v1_5_0.Sensor","Name":"Chassis","Reading":null,"ReadingType":null,"Status":{"Health":null,"State":"Disabled"}}`
	r := NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusOK || r.Partial {
		t.Fatalf("non-health sensor affected result: %s partial=%v findings=%v components=%+v", r.Status, r.Partial, r.Findings, r.Components)
	}
	p.resources[chassis+"/Sensors/61L0"] = `{"@odata.type":"#Sensor.v1_5_0.Sensor","Name":"Chassis","Reading":null,"ReadingType":null,"Status":{"Health":"Warning","State":"Disabled"}}`
	r = NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusWarning {
		t.Fatalf("reported warning lost: %s", r.Status)
	}
}

func TestILOMeasurementAndLogicalNetworkResourcesAreNotMissingHardwareHealth(t *testing.T) {
	p := completeResourceFixture()
	chassis := "/redfish/v1/Chassis/rack-B"
	p.resources[chassis] = fmt.Sprintf(`{"Name":"Chassis","Status":{"Health":"OK"},"Power":{"@odata.id":%q},"Thermal":{"@odata.id":%q},"NetworkAdapters":{"@odata.id":%q}}`, chassis+"/Power", chassis+"/Thermal", chassis+"/NetworkAdapters")
	p.resources[chassis+"/Power"] = fmt.Sprintf(`{"Name":"Power","Status":{"Health":"OK"},"Meter":{"@odata.id":%q}}`, chassis+"/Power/PowerMeter")
	p.resources[chassis+"/Power/PowerMeter"] = `{"@odata.type":"#HpePowerMeter.v2_0_1.HpePowerMeter","Name":"PowerMeter"}`
	r := NewRedfishAdapter(validTarget(PlatformHPEiLO, ProtocolRedfish), p).Check(context.Background())
	for _, f := range r.Findings {
		if f.Code == "redfish-resource-malformed" && f.Source == chassis+"/Power/PowerMeter" {
			t.Fatalf("power measurement treated as missing health: %+v", f)
		}
	}
	p.resources[chassis+"/Power/PowerMeter"] = `{"@odata.type":"#HpePowerMeter.v2_0_1.HpePowerMeter","Name":"PowerMeter","Status":{"Health":"Warning"}}`
	r = NewRedfishAdapter(validTarget(PlatformHPEiLO, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusWarning {
		t.Fatalf("reported warning lost: %s", r.Status)
	}
}

func TestXCCVoltageMeasurementDoesNotClaimMissingBatteryHealth(t *testing.T) {
	p := completeResourceFixture()
	p.resources["/redfish/v1/Chassis/rack-B/Power"] = `{"Name":"Power","Status":{"Health":"OK"},"Voltages":[{"Name":"CMOS Battery","ReadingVolts":3.1,"LowerThresholdCritical":2.5,"Status":{"Health":null,"State":"Enabled"}}]}`
	r := NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusOK || r.Partial {
		t.Fatalf("measurement changed health: %s partial=%v", r.Status, r.Partial)
	}
	p.resources["/redfish/v1/Chassis/rack-B/Power"] = `{"Name":"Power","Status":{"Health":"OK"},"Voltages":[{"Name":"CMOS Battery","ReadingVolts":2.4,"LowerThresholdCritical":2.5,"Status":{"Health":null,"State":"Enabled"}}]}`
	r = NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusCritical {
		t.Fatalf("device threshold violation lost: %s", r.Status)
	}
}
