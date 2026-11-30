package hardware

import (
	"context"
	"strings"
	"testing"
)

func TestILOAggregateNetworkHealthAndIndividualUnknown(t *testing.T) {
	for _, tc := range []struct {
		name, aggregate, portHealth string
		want                        HealthStatus
		partial                     bool
	}{
		{"aggregate healthy, port unreported", "OK", "", StatusOK, false},
		{"aggregate warning, port unreported", "Warning", "", StatusWarning, false},
		{"aggregate healthy, port warning", "OK", `"Status":{"Health":"Warning"},`, StatusWarning, false},
		{"aggregate unknown, port unreported", "", "", StatusUnknown, true},
		{"unrecognized aggregate, port unreported", "VendorUnknown", "", StatusUnknown, true},
		{"unrecognized individual health", "OK", `"Status":{"Health":"VendorUnknown"},`, StatusUnknown, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := completeResourceFixture()
			system := "/redfish/v1/Systems/server-A"
			base := system + "/BaseNetworkAdapters"
			aggregate := ""
			if tc.aggregate != "" {
				aggregate = ` ,"Oem":{"Hpe":{"AggregateHealthStatus":{"Network":{"Status":{"Health":"` + tc.aggregate + `"}}}}}`
			}
			p.resources[system] = `{"Id":"server-A","Name":"Server","Status":{"Health":"OK"},"Processors":{"@odata.id":"` + system + `/Processors"},"Memory":{"@odata.id":"` + system + `/Memory"},"Storage":{"@odata.id":"` + system + `/Storage"},"BaseNetworkAdapters":{"@odata.id":"` + base + `"}` + aggregate + `}`
			p.resources[base] = `{"Members":[{"@odata.id":"` + base + `/3"}],"Members@odata.count":1}`
			p.resources[base+"/3"] = `{"@odata.id":"` + base + `/3","Name":"NIC 3","Status":{"State":"Enabled"},"PhysicalPorts":[{` + tc.portHealth + `"MacAddress":"d4:f5:ef:3f:6f:0f","LinkStatus":null}]}`
			r := NewRedfishAdapter(validTarget(PlatformHPEiLO, ProtocolRedfish), p).Check(context.Background())
			if r.Status != tc.want || r.Partial != tc.partial {
				t.Fatalf("status=%s partial=%v findings=%v coverage=%v", r.Status, r.Partial, r.Findings, r.Coverage)
			}
			if tc.portHealth == "" && !tc.partial {
				found := false
				for _, c := range r.Components {
					if strings.HasPrefix(c.ID, "mac:") {
						found = true
						if !c.Informational || c.Status != StatusUnknown {
							t.Fatalf("missing individual health hidden: %+v", c)
						}
					}
				}
				if !found {
					t.Fatal("port missing")
				}
			}
		})
	}
}

func TestILOReportsUndetectedAMSWhenNetworkHealthUnavailable(t *testing.T) {
	p := completeResourceFixture()
	system := "/redfish/v1/Systems/server-A"
	base := system + "/BaseNetworkAdapters"
	p.resources[system] = `{"Id":"server-A","Name":"Server","Status":{"Health":"OK"},"Processors":{"@odata.id":"` + system + `/Processors"},"Memory":{"@odata.id":"` + system + `/Memory"},"Storage":{"@odata.id":"` + system + `/Storage"},"BaseNetworkAdapters":{"@odata.id":"` + base + `"},"Oem":{"Hpe":{"AggregateHealthStatus":{"AgentlessManagementService":"Unavailable"},"DeviceDiscoveryComplete":{"AMSDeviceDiscovery":"NoAMS"}}}}`
	p.resources[base] = `{"Members":[{"@odata.id":"` + base + `/1"}],"Members@odata.count":1}`
	p.resources[base+"/1"] = `{"@odata.id":"` + base + `/1","Name":"NIC","Status":{"State":"Enabled"},"PhysicalPorts":[{"MacAddress":"d4:f5:ef:3f:6f:0f","LinkStatus":null}]}`
	r := NewRedfishAdapter(validTarget(PlatformHPEiLO, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusUnknown || !r.Partial {
		t.Fatalf("missing network evidence hidden: %s", r.Status)
	}
	for _, check := range r.Coverage {
		if check.ID == "network" && (check.Status != StatusUnknown || check.Skipped) {
			t.Fatalf("inventory masked missing required network health: %+v", check)
		}
	}
	for _, f := range r.Findings {
		if f.Code == "ilo-ams-not-detected" {
			return
		}
	}
	t.Fatal("iLO AMS detection evidence not explained")
}

func TestILOOptionalNetworkWithoutAMS(t *testing.T) {
	const system = "/redfish/v1/Systems/server-A"
	const base = system + "/BaseNetworkAdapters"
	const network = "/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A"
	for _, tc := range []struct {
		name, networkHealth string
		failedResource      string
		amsAvailable        bool
		want                HealthStatus
		partial, skipped    bool
	}{
		{name: "unreported", networkHealth: "OK", want: StatusOK, skipped: true},
		{name: "network warning", networkHealth: "Warning", want: StatusWarning, skipped: true},
		{name: "network critical", networkHealth: "Critical", want: StatusCritical, skipped: true},
		{name: "explicit unknown", networkHealth: "Unknown", want: StatusUnknown, partial: true},
		{name: "core request failed", networkHealth: "OK", failedResource: system + "/Storage/one", want: StatusUnknown, partial: true, skipped: true},
		{name: "network request failed", networkHealth: "OK", failedResource: network, want: StatusUnknown, partial: true, skipped: true},
		{name: "AMS available", networkHealth: "OK", amsAvailable: true, want: StatusUnknown, partial: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := completeResourceFixture()
			if !tc.amsAvailable {
				p.resources[system] = strings.TrimSuffix(p.resources[system], "}") + `,"Oem":{"Hpe":{"AggregateHealthStatus":{"AgentlessManagementService":"Unavailable"},"DeviceDiscoveryComplete":{"AMSDeviceDiscovery":"NoAMS"}}}}`
			}
			p.resources[base] = `{"Members":[{"@odata.id":"` + base + `/1"}],"Members@odata.count":1}`
			p.resources[base+"/1"] = `{"@odata.id":"` + base + `/1","Name":"NIC","Status":{"State":"Enabled"},"PhysicalPorts":[{"MacAddress":"d4:f5:ef:3f:6f:0f","LinkStatus":null}]}`
			p.resources[network] = strings.Replace(p.resources[network], `"Health":"OK"`, `"Health":"`+tc.networkHealth+`"`, 1)
			if tc.failedResource != "" {
				p.codes[tc.failedResource] = 403
			}
			target := validTarget(PlatformHPEiLO, ProtocolRedfish)
			target.OptionalNetworkWithoutAMS = true
			r := NewRedfishAdapter(target, p).Check(context.Background())
			if r.Status != tc.want || r.Partial != tc.partial {
				t.Fatalf("status=%s partial=%v findings=%v coverage=%v", r.Status, r.Partial, r.Findings, r.Coverage)
			}
			for _, check := range r.Coverage {
				if check.ID == "network" && (check.Skipped != tc.skipped || (check.Skipped && check.Status != StatusUnknown)) {
					t.Fatalf("unexpected network coverage: %+v", check)
				}
			}
		})
	}
}
