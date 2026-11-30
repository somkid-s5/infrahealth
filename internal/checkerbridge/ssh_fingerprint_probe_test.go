package checkerbridge

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
	"golang.org/x/crypto/ssh"
)

func TestSSHFingerprintProbeObservesHostKeyWithoutCredentialsOrCommand(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	server := startMemoryFixtureSSHServer(t, signer, nil, 0, nil)
	probe := &SSHFingerprintProbe{Timeout: time.Second}
	fingerprint, err := probe.Probe(context.Background(), domain.Target{
		ID: "probe-target", CheckerKey: domain.CheckerMemory, Endpoint: server.address,
		Configuration: map[string]string{"os": "linux"},
	})
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if fingerprint != server.fingerprint {
		t.Fatalf("Probe() fingerprint = %q, want %q", fingerprint, server.fingerprint)
	}
}

func TestSSHFingerprintEndpointRejectsAmbiguousInput(t *testing.T) {
	for _, endpoint := range []string{"https://host.invalid", "host.invalid/path", "host invalid", "host.invalid:0"} {
		if _, err := normalizeSSHFingerprintEndpoint(endpoint, 22); err == nil {
			t.Errorf("normalizeSSHFingerprintEndpoint(%q) succeeded; want validation error", endpoint)
		}
	}
}
