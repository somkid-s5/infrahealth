package hardware

import (
	"context"
	"testing"
)

func TestRedfishBackplaneChassisInventoryDoesNotImplyMissingDriveHealth(t *testing.T) {
	p := completeResourceFixture()
	base := "/redfish/v1/Chassis/Drive_Backplane_A"
	p.resources["/redfish/v1/Chassis"] = `{"Members":[{"@odata.id":"/redfish/v1/Chassis/rack-B"},{"@odata.id":"/redfish/v1/Chassis/Drive_Backplane_A"}],"Members@odata.count":2}`
	p.resources[base] = `{"@odata.type":"#Chassis.v1_27_0.Chassis","Name":"Backplane 1","Id":"Drive_Backplane_A","ChassisType":"StorageEnclosure"}`
	r := NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusOK || r.Partial {
		t.Fatalf("backplane inventory created missing health: status=%s partial=%v findings=%v", r.Status, r.Partial, r.Findings)
	}
}
