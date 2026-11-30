package hardware

import (
	"context"
	"strings"
	"testing"
)

func hasComponentStatus(result HardwareResult, id string, status HealthStatus) bool {
	for _, component := range result.Components {
		if component.ID == id && component.Status == status {
			return true
		}
	}
	return false
}

func TestDeviceHealthRedfishRollupDecidesOverall(t *testing.T) {
	const system = "/redfish/v1/Systems/server-A"
	const nic = "/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A"
	p := completeResourceFixture()
	p.resources[system] = strings.Replace(p.resources[system], `"Health":"OK"`, `"Health":"Critical","HealthRollup":"OK"`, 1)
	p.resources[nic] = strings.Replace(p.resources[nic], `"Health":"OK"`, `"Health":"Critical"`, 1)
	r := NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusOK || r.DeviceHealth == nil || !hasComponentStatus(r, nic, StatusCritical) {
		t.Fatalf("overall or detail lost: %+v", r)
	}
	// A second system whose rollup cannot be read must prevent an apparent
	// device-wide report derived from the first system alone.
	p.resources["/redfish/v1/Systems"] = `{"Members":[{"@odata.id":"/redfish/v1/Systems/server-A"},{"@odata.id":"/redfish/v1/Systems/other"}],"Members@odata.count":2}`
	r = NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.DeviceHealth != nil || r.Status != StatusCritical || !r.Partial {
		t.Fatalf("incomplete system list supplied an overall verdict: %+v", r)
	}
}

func TestDeviceHealthVendorResponseShapes(t *testing.T) {
	if status := ontapSystemHealthStatus([]byte(`{"status":"ok"}`), 1024); status != StatusOK {
		t.Fatalf("ONTAP live response status = %s", status)
	}
	if status := ontapSystemHealthStatus([]byte(`{"records":[{"status":"degraded"}],"num_records":1}`), 1024); status != StatusWarning {
		t.Fatalf("ONTAP status = %s", status)
	}
	for _, body := range []string{
		`{"Response":{"switch-status-policy-report":{"switch-health":"healthy"}}}`,
		`<Response><switch-status-policy-report><switch-health>healthy</switch-health></switch-status-policy-report></Response>`,
	} {
		if status := fabricRESTDeviceStatus([]byte(body), 1024); status != StatusOK {
			t.Fatalf("Brocade REST status = %s for %s", status, body)
		}
	}
}

func TestDeviceHealthXCCUsesDocumentedServerChassisWhenSystemHasNoRollup(t *testing.T) {
	p := completeResourceFixture()
	p.resources["/redfish/v1/Chassis"] = `{"Members":[{"@odata.id":"/redfish/v1/Chassis/1"}],"Members@odata.count":1}`
	p.resources["/redfish/v1/Chassis/1"] = `{"Id":"1","ChassisType":"RackMount","Status":{"Health":"Warning"}}`
	r := NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusWarning || r.DeviceHealth == nil || r.DeviceHealth.Source != "Lenovo XCC Redfish Chassis/1 (Status.Health)" {
		t.Fatalf("server chassis health not used: %+v", r)
	}
}
