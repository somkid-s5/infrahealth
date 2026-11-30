package app

import (
	"context"
	"github.com/infrahealth/desktop/internal/domain"
	"testing"
)

func TestHardwareUnusedPortsConfigurationRoundTrip(t *testing.T) {
	ctx := context.Background()
	source, _, _ := newServiceTest(t, nil)
	source.checkers[domain.CheckerHardware] = DeterministicChecker{}
	ports := `["/redfish/v1/Chassis/rack/NetworkAdapters/nic/NetworkPorts/2"]`
	_, validation, err := source.SaveTarget(ctx, TargetInput{Name: "iLO", CheckerKey: domain.CheckerHardware, Endpoint: "https://management.invalid", Enabled: true, Configuration: map[string]string{"platform": "ilo-redfish", "unusedPortIds": ports}})
	if err != nil || len(validation) > 0 {
		t.Fatalf("save: %v %v", err, validation)
	}
	encoded, err := source.ExportConfiguration(ctx, "hardware-roundtrip-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	destination, store, _ := newServiceTest(t, nil)
	destination.checkers[domain.CheckerHardware] = DeterministicChecker{}
	if _, err = destination.ImportConfiguration(ctx, encoded, "hardware-roundtrip-passphrase"); err != nil {
		t.Fatal(err)
	}
	targets, err := store.ListTargets(ctx)
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets %v %v", targets, err)
	}
	if targets[0].Configuration["unusedPortIds"] != ports {
		t.Fatalf("exceptions changed: %v", targets[0].Configuration)
	}
	input := TargetInput{ID: targets[0].ID, Name: targets[0].Name, CheckerKey: domain.CheckerHardware, Endpoint: targets[0].Endpoint, Enabled: true, Configuration: map[string]string{"platform": "ilo-redfish", "unusedPortIds": "[]"}}
	updated, validation, err := destination.SaveTarget(ctx, input)
	if err != nil || len(validation) > 0 || updated.Configuration["unusedPortIds"] != "[]" {
		t.Fatalf("remove exception: %v %v", validation, err)
	}
}
