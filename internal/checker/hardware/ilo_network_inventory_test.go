package hardware

import (
	"context"
	"fmt"
	"testing"
)

func TestILONetworkAdapterInventoryWithoutHealthIsNotMalformed(t *testing.T) {
	p := completeResourceFixture()
	chassis := "/redfish/v1/Chassis/rack-B"
	p.resources[chassis+"/NetworkAdapters"] = fmt.Sprintf(`{"Members":[{"@odata.id":%q}],"Members@odata.count":1}`, chassis+"/NetworkAdapters/nic-A")
	id := chassis + "/NetworkAdapters/nic-A"
	p.resources[id] = `{"@odata.type":"#NetworkAdapter.v1_4_0.NetworkAdapter","Name":"Physical instance viewpoint","Controllers":[{"ControllerCapabilities":{"NetworkPortCount":2}}],"NetworkPorts":{"@odata.id":"/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts"}}`
	r := NewRedfishAdapter(validTarget(PlatformHPEiLO, ProtocolRedfish), p).Check(context.Background())
	for _, f := range r.Findings {
		if f.Code == "redfish-resource-malformed" && f.Source == id {
			t.Fatalf("inventory misclassified: %+v", f)
		}
	}
	p.resources[id] = `{"@odata.type":"#NetworkAdapter.v1_4_0.NetworkAdapter","Name":"Adapter","Status":{"Health":"Warning"},"Controllers":[],"NetworkPorts":{"@odata.id":"/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts"}}`
	r = NewRedfishAdapter(validTarget(PlatformHPEiLO, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusWarning {
		t.Fatalf("device warning lost: %s", r.Status)
	}
}
