package domain

import "testing"

func TestAcceptUnknownSSHHostKeysIsLimitedToWarnedFabricOSSSH(t *testing.T) {
	base := Target{
		Name:       "Fabric switch",
		CheckerKey: CheckerHardware,
		Endpoint:   "192.0.2.10:22",
		Configuration: map[string]string{
			"platform": "fabric-os",
			"protocol": "ssh",
		},
		Transport: TransportPolicy{AcceptUnknownSSHHostKeys: true},
	}

	if got := ValidateTarget(base); len(got) != 1 || got[0].Field != "configuration.transportWarning" {
		t.Fatalf("validation without warning = %#v, want a visible warning requirement", got)
	}

	base.Configuration["transportWarning"] = "Approved legacy SSH compatibility for this switch"
	if got := ValidateTarget(base); len(got) != 0 {
		t.Fatalf("valid warned Fabric OS SSH policy returned errors: %#v", got)
	}

	base.Configuration["platform"] = "redfish"
	if got := ValidateTarget(base); len(got) != 1 || got[0].Field != "transport.acceptUnknownSSHHostKeys" {
		t.Fatalf("non-Fabric SSH policy validation = %#v, want incompatibility error", got)
	}
}
