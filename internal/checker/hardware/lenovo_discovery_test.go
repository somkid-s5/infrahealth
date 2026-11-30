package hardware

import (
	"context"
	"testing"
)

type lenovoDiscoveryFixture struct {
	controllerStatus string
	driveStatus      string
	controllerError  bool
	inventory        string
	calls            int
}

func (f *lenovoDiscoveryFixture) GetLenovo(context.Context, LenovoEndpoint, int) (HTTPResponse, error) {
	return response([]byte(`[{"id":"array-42","status":"optimal","driveCount":1,"controllers":[{"controllerId":"A"},{"controllerId":"B"}]}]`)), nil
}

func (f *lenovoDiscoveryFixture) GetLenovoMembers(_ context.Context, id string, endpoint LenovoEndpoint) (HTTPResponse, error) {
	f.calls++
	if id != "array-42" {
		return HTTPResponse{}, ErrUnsupported
	}
	if endpoint == LenovoControllersEndpoint {
		if f.controllerError {
			return HTTPResponse{StatusCode: 403}, nil
		}
		return response([]byte(`[{"id":"A","status":"` + f.controllerStatus + `"},{"id":"B","status":"optimal"}]`)), nil
	}
	if endpoint == LenovoDrivesEndpoint {
		return response([]byte(`[{"id":"disk-1","status":"` + f.driveStatus + `"}]`)), nil
	}
	if endpoint == LenovoInventoryEndpoint {
		if f.inventory != "" {
			return response([]byte(f.inventory)), nil
		}
		return response([]byte(`{"fans":[{"id":"fan-1","status":"optimal"}],"powerSupplies":[{"id":"power-1","status":"optimal"}],"thermalSensors":[{"id":"temp-1","status":"optimal"}],"cacheMemoryDimms":[{"cacheMemoryDimmRef":"ram-1","status":"optimal"}],"fibrePorts":[{"id":"port-1","linkStatus":"up","isDegraded":false}],"iscsiPorts":[],"ethernetPorts":[]}`)), nil
	}
	return HTTPResponse{}, ErrUnsupported
}

func TestLenovoDEArrayStatusRemainsAvailableWithIncompleteControllers(t *testing.T) {
	p := &lenovoDiscoveryFixture{controllerStatus: "optimal", driveStatus: "optimal", controllerError: true}
	r := NewLenovoAdapter(validTarget(PlatformLenovoDE, ProtocolREST), p).Check(context.Background())
	if r.Status != StatusOK || !r.Partial || r.DeviceHealth == nil {
		t.Fatalf("inaccessible controllers: status=%s partial=%v", r.Status, r.Partial)
	}
}

func TestLenovoDEIncompleteInventoryDoesNotHideFailedDrive(t *testing.T) {
	p := &lenovoDiscoveryFixture{controllerStatus: "optimal", driveStatus: "failed", inventory: `{"fans":[]}`}
	r := NewLenovoAdapter(validTarget(PlatformLenovoDE, ProtocolREST), p).Check(context.Background())
	if r.Status != StatusOK || !r.Partial || !hasComponentStatus(r, "array-42/drives/disk-1", StatusCritical) {
		t.Fatalf("failed drive hidden: status=%s partial=%v", r.Status, r.Partial)
	}
}

func TestLenovoSystemIDCannotEscapeReviewedPath(t *testing.T) {
	for _, id := range []string{"", "..", "../other", "a/b", "a?x", "https://other", "%2e%2e"} {
		if ValidLenovoSystemID(id) {
			t.Errorf("unsafe ID accepted: %q", id)
		}
	}
	if !ValidLenovoSystemID("array-42") {
		t.Fatal("valid discovered ID rejected")
	}
}

func TestLenovoPortExceptionDoesNotHideDegradedController(t *testing.T) {
	inventory := `{"fans":[{"id":"fan-1","status":"optimal"}],"powerSupplies":[{"id":"power-1","status":"optimal"}],"thermalSensors":[{"id":"temp-1","status":"optimal"}],"cacheMemoryDimms":[{"cacheMemoryDimmRef":"ram-1","status":"optimal"}],"fibrePorts":[{"id":"port-1","linkStatus":"down","isDegraded":false}],"iscsiPorts":[],"ethernetPorts":[]}`
	target := validTarget(PlatformLenovoDE, ProtocolREST)
	target.UnusedPortIDs = []string{"array-42/fibrePorts/port-1"}
	p := &lenovoDiscoveryFixture{controllerStatus: "optimal", driveStatus: "optimal", inventory: inventory}
	r := NewLenovoAdapter(target, p).Check(context.Background())
	if r.Status != StatusOK {
		t.Fatalf("excluded link down: %s", r.Status)
	}
	p.controllerStatus = "degraded"
	r = NewLenovoAdapter(target, p).Check(context.Background())
	if r.Status != StatusOK || !hasComponentStatus(r, "array-42/controllers/A", StatusWarning) {
		t.Fatalf("controller warning hidden: %s", r.Status)
	}
}

func TestLenovoInventoryWarningIsNotHiddenByHealthySystem(t *testing.T) {
	inventory := `{"fans":[{"id":"fan-1","status":"optimal"}],"powerSupplies":[{"id":"power-1","status":"optimal"}],"thermalSensors":[{"id":"temp-1","status":"optimal"}],"cacheMemoryDimms":[{"cacheMemoryDimmRef":"ram-1","status":"optimal"}],"fibrePorts":[{"id":"port-1","linkStatus":"up","isDegraded":false}],"iscsiPorts":[],"ethernetPorts":[],"batteries":[{"id":"battery-1","status":"degraded"}]}`
	p := &lenovoDiscoveryFixture{controllerStatus: "optimal", driveStatus: "optimal", inventory: inventory}
	r := NewLenovoAdapter(validTarget(PlatformLenovoDE, ProtocolREST), p).Check(context.Background())
	if r.Status != StatusOK || !hasComponentStatus(r, "array-42/batteries/battery-1", StatusWarning) {
		t.Fatalf("battery warning hidden: %s %+v", r.Status, r.Components)
	}
}

func TestLenovoDEDiscoversControllerAndDriveHealth(t *testing.T) {
	for _, tc := range []struct {
		controller, drive string
		want              HealthStatus
	}{{"optimal", "optimal", StatusOK}, {"degraded", "optimal", StatusWarning}, {"optimal", "failed", StatusCritical}, {"mystery", "optimal", StatusUnknown}} {
		p := &lenovoDiscoveryFixture{controllerStatus: tc.controller, driveStatus: tc.drive}
		r := NewLenovoAdapter(validTarget(PlatformLenovoDE, ProtocolREST), p).Check(context.Background())
		expectedID := "array-42/controllers/A"
		if tc.drive == "failed" {
			expectedID = "array-42/drives/disk-1"
		}
		if r.Status != StatusOK || !hasComponentStatus(r, expectedID, tc.want) || p.calls != 3 {
			t.Errorf("controller=%s drive=%s: status=%s calls=%d findings=%+v", tc.controller, tc.drive, r.Status, p.calls, r.Findings)
		}
	}
}
