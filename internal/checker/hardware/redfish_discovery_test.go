package hardware

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type resourceFixturePort struct {
	resources map[string]string
	codes     map[string]int
	calls     []string
}

func (p *resourceFixturePort) GetRedfish(context.Context, RedfishEndpoint, int) (HTTPResponse, error) {
	return HTTPResponse{}, ErrUnsupported
}
func (p *resourceFixturePort) GetRedfishResource(_ context.Context, resource string) (HTTPResponse, error) {
	p.calls = append(p.calls, resource)
	if code := p.codes[resource]; code != 0 {
		return HTTPResponse{StatusCode: code}, nil
	}
	if body, ok := p.resources[resource]; ok {
		return response([]byte(body)), nil
	}
	return HTTPResponse{StatusCode: 404}, nil
}
func completeResourceFixture() *resourceFixturePort {
	p := &resourceFixturePort{resources: map[string]string{}, codes: map[string]int{}}
	p.resources["/redfish/v1/"] = `{"RedfishVersion":"1.6.0","Systems":{"@odata.id":"/redfish/v1/Systems"},"Chassis":{"@odata.id":"/redfish/v1/Chassis"}}`
	p.resources["/redfish/v1/Systems"] = `{"Members":[{"@odata.id":"/redfish/v1/Systems/server-A"}],"Members@odata.count":1}`
	p.resources["/redfish/v1/Chassis"] = `{"Members":[{"@odata.id":"/redfish/v1/Chassis/rack-B"}],"Members@odata.count":1}`
	p.resources["/redfish/v1/Systems/server-A"] = `{"Id":"server-A","Name":"Server","Status":{"Health":"OK"},"Processors":{"@odata.id":"/redfish/v1/Systems/server-A/Processors"},"Memory":{"@odata.id":"/redfish/v1/Systems/server-A/Memory"},"Storage":{"@odata.id":"/redfish/v1/Systems/server-A/Storage"}}`
	p.resources["/redfish/v1/Chassis/rack-B"] = `{"Id":"rack-B","Name":"Chassis","Status":{"Health":"OK"},"Power":{"@odata.id":"/redfish/v1/Chassis/rack-B/Power"},"Thermal":{"@odata.id":"/redfish/v1/Chassis/rack-B/Thermal"},"NetworkAdapters":{"@odata.id":"/redfish/v1/Chassis/rack-B/NetworkAdapters"}}`
	for _, category := range []string{"Processors", "Memory", "Storage"} {
		base := "/redfish/v1/Systems/server-A/" + category
		p.resources[base] = fmt.Sprintf(`{"Members":[{"@odata.id":%q}],"Members@odata.count":1}`, base+"/one")
		p.resources[base+"/one"] = fmt.Sprintf(`{"@odata.id":%q,"Name":%q,"Status":{"Health":"OK"}}`, base+"/one", category)
	}
	for _, category := range []string{"Power", "Thermal"} {
		p.resources["/redfish/v1/Chassis/rack-B/"+category] = fmt.Sprintf(`{"Name":%q,"Status":{"Health":"OK"}}`, category)
	}
	p.resources["/redfish/v1/Chassis/rack-B/NetworkAdapters"] = `{"Members":[{"@odata.id":"/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A"}],"Members@odata.count":1}`
	p.resources["/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A"] = `{"@odata.id":"/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A","Name":"Adapter 2","Status":{"Health":"OK"},"NetworkPorts":{"@odata.id":"/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts"}}`
	p.resources["/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts"] = `{"Members":[{"@odata.id":"/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts/2"}],"Members@odata.count":1}`
	p.resources["/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts/2"] = `{"@odata.id":"/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts/2","Name":"Port 2","Status":{"Health":"OK"},"LinkStatus":"LinkUp"}`
	return p
}

type parallelResourceFixture struct {
	*resourceFixturePort
	mu      sync.Mutex
	peers   map[string]bool
	waiting int
	ready   chan struct{}
}

func (*parallelResourceFixture) ConcurrentRedfishReads() bool { return true }

func (p *parallelResourceFixture) GetRedfishResource(ctx context.Context, resource string) (HTTPResponse, error) {
	if p.peers[resource] {
		p.mu.Lock()
		p.waiting++
		if p.waiting == len(p.peers) {
			close(p.ready)
		}
		p.mu.Unlock()
		select {
		case <-p.ready:
		case <-ctx.Done():
			return HTTPResponse{}, ctx.Err()
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.resourceFixturePort.GetRedfishResource(ctx, resource)
}

func TestRedfishSiblingReadsOverlapAndKeepEvidence(t *testing.T) {
	collection := "/redfish/v1/Systems/server-A/Processors"
	first, second := collection+"/one", collection+"/two"
	fixture := completeResourceFixture()
	fixture.resources[collection] = fmt.Sprintf(`{"Members":[{"@odata.id":%q},{"@odata.id":%q}],"Members@odata.count":2}`, first, second)
	fixture.resources[second] = `{"Name":"Second processor","Status":{"Health":"Warning"}}`
	target := validTarget(PlatformRedfish, ProtocolRedfish)
	adapter := NewRedfishAdapter(target, fixture)
	adapter.Now = func() time.Time { return time.Unix(60, 0) }
	want := adapter.Check(context.Background())
	requests := len(fixture.calls)
	fixture.calls = nil

	parallel := &parallelResourceFixture{resourceFixturePort: fixture, peers: map[string]bool{first: true, second: true}, ready: make(chan struct{})}
	adapter.Port = parallel
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got := adapter.Check(ctx)
	if parallel.waiting != 2 || len(fixture.calls) != requests || !reflect.DeepEqual(got, want) {
		t.Fatalf("parallel discovery changed the result or request count: want %s/%d, got %s/%d with %d sibling reads",
			want.Status, requests, got.Status, len(fixture.calls), parallel.waiting)
	}
}

func TestRedfishDiscoveryHealthAndPortPolicy(t *testing.T) {
	portID := "/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts/2"
	for _, tc := range []struct {
		name, health, link string
		unused             bool
		want               HealthStatus
	}{
		{"complete healthy", "OK", "LinkUp", false, StatusOK},
		{"link down", "OK", "LinkDown", false, StatusOK},
		{"unused link", "OK", "LinkDown", true, StatusOK},
		{"unused cannot hide adapter degradation", "Warning", "LinkDown", true, StatusWarning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := completeResourceFixture()
			p.resources[portID] = fmt.Sprintf(`{"@odata.id":%q,"Name":"Port 2","Status":{"Health":"OK"},"LinkStatus":%q}`, portID, tc.link)
			nic := "/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A"
			p.resources[nic] = fmt.Sprintf(`{"@odata.id":%q,"Name":"Adapter 2","Status":{"Health":"OK","HealthRollup":%q},"NetworkPorts":{"@odata.id":%q}}`, nic, tc.health, nic+"/NetworkPorts")
			target := validTarget(PlatformRedfish, ProtocolRedfish)
			if tc.unused {
				target.UnusedPortIDs = []string{portID}
			}
			r := NewRedfishAdapter(target, p).Check(context.Background())
			if r.Status != tc.want {
				t.Fatalf("got %s want %s: %v %v", r.Status, tc.want, r.Coverage, r.Findings)
			}
			for _, call := range p.calls {
				if call == "/redfish/v1/Systems/1" {
					t.Fatal("used hardcoded system ID")
				}
			}
		})
	}
}

func TestRedfishMissingHealthCannotBeOK(t *testing.T) {
	for _, code := range []int{403, 404, 500} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			p := completeResourceFixture()
			p.codes["/redfish/v1/Systems/server-A/Memory/one"] = code
			r := NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
			if r.Status != StatusUnknown || !r.Partial {
				t.Fatalf("got %s partial=%v", r.Status, r.Partial)
			}
		})
	}
	p := completeResourceFixture()
	p.resources["/redfish/v1/Systems/server-A/Memory/one"] = `{"Name":"DIMM","Status":{"State":"Enabled"}}`
	if r := NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background()); r.Status != StatusUnknown {
		t.Fatalf("inventory treated as health: %s", r.Status)
	}
}

func TestThermalMetricsInventoryIsNotRequiredHealth(t *testing.T) {
	p := completeResourceFixture()
	chassis := "/redfish/v1/Chassis/rack-B"
	p.resources[chassis] = `{"Id":"rack-B","Name":"Chassis","Status":{"Health":"OK"},"Power":{"@odata.id":"/redfish/v1/Chassis/rack-B/Power"},"Thermal":{"@odata.id":"/redfish/v1/Chassis/rack-B/Thermal"},"NetworkAdapters":{"@odata.id":"/redfish/v1/Chassis/rack-B/NetworkAdapters"},"ThermalSubsystem":{"@odata.id":"/redfish/v1/Chassis/rack-B/ThermalSubsystem/ThermalMetrics"}}`
	p.resources[chassis+"/ThermalSubsystem/ThermalMetrics"] = `{"@odata.type":"#ThermalMetrics.v1_0_1.ThermalMetrics","Id":"ThermalMetrics","Name":"Thermal Metrics"}`
	r := NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusOK || r.Partial {
		t.Fatalf("telemetry incorrectly required health: %s partial=%v findings=%v", r.Status, r.Partial, r.Findings)
	}
	p.resources[chassis+"/ThermalSubsystem/ThermalMetrics"] = `{"@odata.type":"#ThermalMetrics.v1_0_1.ThermalMetrics","Id":"ThermalMetrics","Name":"Thermal Metrics","Status":{"Health":"Warning"}}`
	r = NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusWarning {
		t.Fatalf("reported metrics warning lost: %s", r.Status)
	}
	p.resources[chassis+"/ThermalSubsystem/ThermalMetrics"] = `{"@odata.type":"#ThermalMetrics.v1_0_1.ThermalMetrics","Id":"ThermalMetrics","Name":"Thermal Metrics","Status":{"Health":null}}`
	r = NewRedfishAdapter(validTarget(PlatformLenovoXCC, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusUnknown {
		t.Fatalf("explicit unknown metrics health lost: %s", r.Status)
	}
}

func TestRedfishPaginationAndPolicy(t *testing.T) {
	for _, resource := range []string{"https://evil.invalid/redfish/v1/Systems", "//evil.invalid/redfish/v1/Systems", "/redfish/v1/Systems/../Managers", "/redfish/v1/Systems/A/Actions/Reset", "/redfish/v1/Systems/A?secret=1", "/redfish/v1/Systems/A%2fActions"} {
		if ValidRedfishResource(resource) {
			t.Errorf("accepted %q", resource)
		}
	}
	p := completeResourceFixture()
	base := "/redfish/v1/Systems/server-A/Memory"
	p.resources[base] = `{"Members":[],"Members@odata.nextLink":"/redfish/v1/Systems/server-A/Memory?$skip=1"}`
	p.resources[base+"?$skip=1"] = `{"Members":[{"@odata.id":"/redfish/v1/Systems/server-A/Memory/one"}]}`
	r := NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusOK {
		t.Fatalf("followed pagination: %s %v", r.Status, r.Findings)
	}
	p = completeResourceFixture()
	p.resources[base] = `{"Members":[],"Members@odata.nextLink":"https://evil.invalid/redfish/v1/Systems"}`
	r = NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusUnknown {
		t.Fatalf("invalid next link: %s", r.Status)
	}
}

func TestILO5EmbeddedPhysicalPortsAndDegradedAdapter(t *testing.T) {
	p := completeResourceFixture()
	base := "/redfish/v1/Systems/server-A/BaseNetworkAdapters"
	p.resources[base] = fmt.Sprintf(`{"Members":[{"@odata.id":%q}],"Members@odata.count":1}`, base+"/2")
	p.resources[base+"/2"] = fmt.Sprintf(`{"@odata.id":%q,"Name":"Adapter 2","Status":{"Health":"Warning"},"PhysicalPorts":[{"PortNumber":2,"LinkStatus":"LinkDown"}]}`, base+"/2")
	target := validTarget(PlatformHPEiLO, ProtocolRedfish)
	r := NewRedfishAdapter(target, p).Check(context.Background())
	if r.Status != StatusWarning {
		t.Fatalf("iLO5 degraded adapter: %s %v", r.Status, r.Findings)
	}
	found := false
	for _, c := range r.Components {
		if c.LinkStatus == "LinkDown" {
			found = true
			target.UnusedPortIDs = []string{c.ID}
		}
	}
	if !found {
		t.Fatal("embedded physical port was not collected")
	}
	r = NewRedfishAdapter(target, p).Check(context.Background())
	if r.Status != StatusWarning {
		t.Fatalf("unused port hid adapter degradation: %s", r.Status)
	}
}

func TestRedfishCollectionCountAndUnknownLink(t *testing.T) {
	p := completeResourceFixture()
	p.resources["/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts"] = `{"Members":[],"Members@odata.count":2}`
	r := NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusUnknown {
		t.Fatalf("missing collection members: %s", r.Status)
	}
	p = completeResourceFixture()
	p.resources["/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A/NetworkPorts/2"] = `{"Name":"Port 2","Status":{"Health":"OK"},"LinkStatus":"Unknown"}`
	r = NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusUnknown {
		t.Fatalf("unknown link: %s", r.Status)
	}
}

func TestRedfishResourceBoundsAndPaginationCycle(t *testing.T) {
	if !ValidRedfishResource("/redfish/v1/Chassis/rack/PowerSubsystem/PowerSupplies/PSU1") {
		t.Fatal("singleton subsystem child resource rejected")
	}
	p := completeResourceFixture()
	base := "/redfish/v1/Systems/server-A/Memory"
	p.resources[base] = fmt.Sprintf(`{"Members":[{"@odata.id":%q}],"Members@odata.count":1,"Members@odata.nextLink":%q}`, base+"/one", base)
	r := NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusUnknown {
		t.Fatalf("pagination cycle: %s", r.Status)
	}
	p = completeResourceFixture()
	target := validTarget(PlatformRedfish, ProtocolRedfish)
	target.MaxItems = 3
	r = NewRedfishAdapter(target, p).Check(context.Background())
	if r.Status != StatusUnknown || len(p.calls) > 3 {
		t.Fatalf("unbounded resources: %s %d calls", r.Status, len(p.calls))
	}
	if normalizedRedfishResource("https://management.invalid", "https://management.invalid/redfish/v1/Systems/A") != "/redfish/v1/Systems/A" {
		t.Fatal("same-origin absolute resource rejected")
	}
	if normalizedRedfishResource("https://management.invalid", "https://other.invalid/redfish/v1/Systems/A") != "" {
		t.Fatal("cross-origin resource accepted")
	}
}

func TestRedfishLargeSensorInventoryDoesNotStarveCoreHardware(t *testing.T) {
	p := completeResourceFixture()
	chassis := "/redfish/v1/Chassis/rack-B"
	p.resources[chassis] = `{"Id":"rack-B","Name":"Chassis","Status":{"Health":"OK"},"Power":{"@odata.id":"/redfish/v1/Chassis/rack-B/Power"},"Thermal":{"@odata.id":"/redfish/v1/Chassis/rack-B/Thermal"},"NetworkAdapters":{"@odata.id":"/redfish/v1/Chassis/rack-B/NetworkAdapters"},"Sensors":{"@odata.id":"/redfish/v1/Chassis/rack-B/Sensors"}}`
	members := ""
	for i := 0; i < 30; i++ {
		resource := fmt.Sprintf("%s/Sensors/%02d", chassis, i)
		members += fmt.Sprintf(`{"@odata.id":%q},`, resource)
		p.resources[resource] = fmt.Sprintf(`{"@odata.id":%q,"Name":"Sensor","Status":{"Health":"OK"}}`, resource)
	}
	p.resources[chassis+"/Sensors"] = `{"Members":[` + strings.TrimSuffix(members, ",") + `],"Members@odata.count":30}`
	target := validTarget(PlatformRedfish, ProtocolRedfish)
	target.MaxItems = 20
	r := NewRedfishAdapter(target, p).Check(context.Background())
	if !r.Partial {
		t.Fatal("bounded sensor collection must remain incomplete")
	}
	for _, cat := range []string{"system", "processors", "memory", "power", "thermal", "storage", "network"} {
		found := false
		for _, coverage := range r.Coverage {
			if coverage.ID == cat && coverage.Status == StatusOK {
				found = true
			}
		}
		if !found {
			t.Errorf("core %s was starved by sensor inventory: calls=%v", cat, p.calls)
		}
	}
}

func TestRedfishSystemHealthIgnoresWatchdogConfigurationWithoutHealth(t *testing.T) {
	p := completeResourceFixture()
	p.resources["/redfish/v1/Systems/server-A"] = `{"Id":"server-A","Name":"Server","Status":{"Health":"OK"},"HostWatchdogTimer":{"Status":{"State":"Enabled"}},"Processors":{"@odata.id":"/redfish/v1/Systems/server-A/Processors"},"Memory":{"@odata.id":"/redfish/v1/Systems/server-A/Memory"},"Storage":{"@odata.id":"/redfish/v1/Systems/server-A/Storage"}}`
	r := NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusOK {
		t.Fatalf("watchdog configuration created false unknown: status=%s findings=%v", r.Status, r.Findings)
	}
	p.resources["/redfish/v1/Systems/server-A"] = strings.Replace(p.resources["/redfish/v1/Systems/server-A"], `"State":"Enabled"`, `"State":"Enabled","Health":"Warning"`, 1)
	r = NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusWarning {
		t.Fatalf("reported watchdog warning suppressed: %s", r.Status)
	}
	p.resources["/redfish/v1/Systems/server-A"] = strings.Replace(p.resources["/redfish/v1/Systems/server-A"], `"Health":"Warning"`, `"Health":null`, 1)
	r = NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusUnknown {
		t.Fatalf("explicit unknown health suppressed: %s", r.Status)
	}
}

func TestLenovoSamePhysicalPortAliasesAreCountedOnce(t *testing.T) {
	port := completeResourceFixture()
	adapter := "/redfish/v1/Chassis/rack-B/NetworkAdapters/nic-A"
	port.resources[adapter] = fmt.Sprintf(`{"@odata.id":%q,"Name":"NIC","Status":{"Health":"OK"},"Ports":{"@odata.id":%q},"NetworkPorts":{"@odata.id":%q}}`, adapter, adapter+"/Ports", adapter+"/NetworkPorts")
	for _, collection := range []string{"Ports", "NetworkPorts"} {
		base := adapter + "/" + collection
		port.resources[base] = fmt.Sprintf(`{"Members":[{"@odata.id":%q}],"Members@odata.count":1}`, base+"/2")
		port.resources[base+"/2"] = fmt.Sprintf(`{"@odata.id":%q,"Name":"Port 2","Status":{"Health":"OK"},"LinkStatus":"Down","Oem":{"Lenovo":{"PhysicalPortMacAddress":"043201EE9583"}}}`, base+"/2")
	}
	target := validTarget(PlatformLenovoXCC, ProtocolRedfish)
	r := NewRedfishAdapter(target, port).Check(context.Background())
	count := 0
	for _, c := range r.Components {
		if c.Kind == ComponentPort {
			count++
		}
	}
	if count != 1 || r.Status != StatusOK {
		t.Fatalf("aliases produced %d ports status %s: %+v", count, r.Status, r.Components)
	}
	target.UnusedPortIDs = []string{adapter + "/NetworkPorts/2"}
	r = NewRedfishAdapter(target, port).Check(context.Background())
	if r.Status != StatusOK {
		t.Fatalf("old unused-port ID stopped working: %s %v", r.Status, r.Findings)
	}
}

func TestLenovoPortAliasPreservesLegacyIDWithoutODataID(t *testing.T) {
	body := []byte(`{"Id":"2","Name":"Port 2","Status":{"Health":"OK"},"LinkStatus":"Down","Oem":{"Lenovo":{"PhysicalPortMacAddress":"043201EE9583"}}}`)
	d, err := parseGenericDocument(body, DefaultMaxResponseSize, "redfish:/redfish/v1/Chassis/1/NetworkAdapters/slot-9/Ports/2", "Lenovo", "XCC")
	if err != nil || len(d.Components) != 1 {
		t.Fatalf("parse failed: %v", err)
	}
	if len(d.Components[0].Aliases) != 1 || d.Components[0].Aliases[0] != "redfish:/redfish/v1/Chassis/1/NetworkAdapters/slot-9/Ports/2/2" {
		t.Fatalf("legacy ID lost: %+v", d.Components[0])
	}
}

func TestXCCDisabledDimmSensorRequiresConfirmedEmptySlot(t *testing.T) {
	p := completeResourceFixture()
	base := "/redfish/v1/Systems/server-A/Memory"
	p.resources[base] = fmt.Sprintf(`{"Members":[{"@odata.id":%q},{"@odata.id":%q}],"Members@odata.count":2}`, base+"/one", base+"/1")
	p.resources[base+"/1"] = fmt.Sprintf(`{"@odata.id":%q,"Name":"DIMM 1","Status":{"Health":null,"State":"Absent"}}`, base+"/1")
	p.resources["/redfish/v1/Chassis/rack-B/Thermal"] = `{"Name":"Thermal","Status":{"Health":"OK"},"Temperatures":[{"Name":"DIMM 1 Temp","Status":{"Health":null,"State":"Disabled"}}]}`
	target := validTarget(PlatformLenovoXCC, ProtocolRedfish)
	r := NewRedfishAdapter(target, p).Check(context.Background())
	if r.Status != StatusOK || r.Partial {
		t.Fatalf("confirmed empty slot sensor not reconciled: %s partial=%v findings=%v", r.Status, r.Partial, r.Findings)
	}
	p.resources[base+"/1"] = fmt.Sprintf(`{"@odata.id":%q,"Name":"DIMM 1","Status":{"Health":"OK","State":"Enabled"}}`, base+"/1")
	r = NewRedfishAdapter(target, p).Check(context.Background())
	if r.Status != StatusUnknown || !r.Partial {
		t.Fatalf("disabled sensor for installed RAM hidden: %s partial=%v", r.Status, r.Partial)
	}
	p.resources[base+"/1"] = fmt.Sprintf(`{"@odata.id":%q,"Name":"DIMM 1","Status":{"Health":null,"State":"Absent"}}`, base+"/1")
	p.resources["/redfish/v1/Chassis/rack-B/Thermal"] = strings.Replace(p.resources["/redfish/v1/Chassis/rack-B/Thermal"], `"Health":null`, `"Health":"Warning"`, 1)
	r = NewRedfishAdapter(target, p).Check(context.Background())
	if r.Status != StatusWarning {
		t.Fatalf("explicit sensor warning hidden: %s", r.Status)
	}
}

func TestILOStandardNetworkCanSatisfyCoverageWithoutUnadvertisedLegacyCollection(t *testing.T) {
	p := completeResourceFixture()
	r := NewRedfishAdapter(validTarget(PlatformHPEiLO, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusOK {
		t.Fatalf("complete standard network evidence: %s %v", r.Status, r.Findings)
	}
}

func TestRedfishTrailingSlashAliasesAreFetchedOnce(t *testing.T) {
	p := completeResourceFixture()
	resource := "/redfish/v1/Systems/server-A/Memory/one"
	p.resources[resource] = fmt.Sprintf(`{"@odata.id":%q,"Name":"DIMM","Status":{"Health":"OK"}}`, resource+"/")
	r := NewRedfishAdapter(validTarget(PlatformRedfish, ProtocolRedfish), p).Check(context.Background())
	if r.Status != StatusOK {
		t.Fatalf("alias requested as a second resource: %s %v", r.Status, r.Findings)
	}
	for _, call := range p.calls {
		if call == resource+"/" {
			t.Fatal("fetched trailing slash alias twice")
		}
	}
}

func TestILOPhysicalPortsUseDistinctStableMACIdentities(t *testing.T) {
	body := []byte(`{"Name":"Adapter 2","Status":{"Health":"Warning"},"PhysicalPorts":[{"MacAddress":"f4:03:43:e8:a9:60","LinkStatus":"LinkUp","Oem":{"Hpe":{"PortNumber":1}},"Status":{"Health":"OK"}},{"MacAddress":"f4:03:43:e8:a9:68","LinkStatus":"LinkDown","Oem":{"Hpe":{"PortNumber":2}},"Status":{"Health":"Warning"}}]}`)
	r, err := ParseRedfish(body)
	if err != nil {
		t.Fatal(err)
	}
	ports := map[string]string{}
	for _, c := range r.Components {
		if c.Kind == ComponentPort {
			ports[c.ID] = c.Name
		}
	}
	if len(ports) != 2 {
		t.Fatalf("ports merged: %v", ports)
	}
	names := map[string]bool{}
	for _, name := range ports {
		names[name] = true
	}
	if !names["Port 1"] || !names["Port 2"] {
		t.Fatalf("OEM port numbers lost: %v", ports)
	}
}
