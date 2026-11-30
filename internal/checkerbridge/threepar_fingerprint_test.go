package checkerbridge

import (
	"github.com/infrahealth/desktop/internal/domain"
	"testing"
)

func TestThreePARFingerprintUsesSSHHostNotWebPort(t *testing.T) {
	target := domain.Target{CheckerKey: domain.CheckerHardware, Endpoint: "https://192.0.2.20:8080", Configuration: map[string]string{"platform": "hpe-primera", "protocol": "rest"}}
	address, err := sshFingerprintEndpoint(target)
	if err != nil || address != "192.0.2.20:22" {
		t.Fatalf("address=%q error=%v", address, err)
	}
}
