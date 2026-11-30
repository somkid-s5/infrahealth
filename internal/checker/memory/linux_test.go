package memory

import (
	"context"
	"errors"
	"testing"
)

func TestLinuxMemoryCommandIsImmutable(t *testing.T) {
	command, ok := FixedLinuxCommand(LinuxCommandMemory)
	if !ok || command != "free -b" {
		t.Fatalf("FixedLinuxCommand(memory) = %q, %v, want free -b", command, ok)
	}
	if _, ok := FixedLinuxCommand(LinuxCommand("rm -rf /")); ok {
		t.Fatal("arbitrary Linux command was accepted")
	}
}

func TestParseLinuxMemoryOutputUsesAvailableColumn(t *testing.T) {
	result, err := ParseLinuxMemoryOutput(""+
		"              total        used        free      shared  buff/cache   available\n"+
		"Mem:     17179869184 6425677824 2252341248  12345678  8491849216 10737418240\n", Target{ID: "l", Name: "LINUX-01", Host: "192.0.2.20", OS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Measurements.AvailableBytes != 10737418240 {
		t.Fatalf("available bytes = %d, want 10737418240", result.Measurements.AvailableBytes)
	}
	if result.Status != StatusOK {
		t.Fatalf("status = %q, want OK", result.Status)
	}
}

func TestLinuxMemoryOutputWithoutAvailableFallsBackToFree(t *testing.T) {
	result, err := ParseLinuxMemoryOutput("Mem: 1000 800 99 0 99", Target{ID: "l", Name: "LINUX-01", Host: "192.0.2.20", OS: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Measurements.AvailableBytes != 99 {
		t.Fatalf("available bytes = %d, want free fallback 99", result.Measurements.AvailableBytes)
	}
	if result.Status != StatusCritical {
		t.Fatalf("status = %q, want CRITICAL", result.Status)
	}
}

type fakeSSHSession struct {
	fingerprint string
	stdout      string
	stderr      string
	err         error
	commands    []string
	closed      bool
}

func (f *fakeSSHSession) Fingerprint() string { return f.fingerprint }
func (f *fakeSSHSession) Run(_ context.Context, command string, _ int) (string, string, error) {
	f.commands = append(f.commands, command)
	return f.stdout, f.stderr, f.err
}
func (f *fakeSSHSession) Close() error {
	f.closed = true
	return nil
}

type fakeSSHConnector struct {
	session *fakeSSHSession
	request SSHDialRequest
	err     error
}

func (f *fakeSSHConnector) Dial(_ context.Context, request SSHDialRequest) (SSHSession, error) {
	f.request = request
	if f.err != nil {
		return nil, f.err
	}
	return f.session, nil
}

type fakeFingerprintConfirmer struct {
	accepted bool
	calls    int
}

func (f *fakeFingerprintConfirmer) Confirm(context.Context, Target, string) (bool, error) {
	f.calls++
	return f.accepted, nil
}

func TestLinuxTOFUConfirmsFirstUseAndRejectsChange(t *testing.T) {
	store := NewMemoryFingerprintStore()
	confirmer := &fakeFingerprintConfirmer{accepted: true}
	first := &fakeSSHSession{fingerprint: "SHA256:first", stdout: "Mem: 1000 200 100 0 700 800"}
	collector := NewLinuxCollector(&fakeSSHConnector{session: first}, store, confirmer)
	target := Target{ID: "linux-1", Name: "LINUX-01", Host: "192.0.2.20", OS: "linux", Port: 22}
	firstResult := collector.Run(context.Background(), RunRequest{Target: target, Credential: Credential{Username: "operator", Password: "secret"}})
	if firstResult.Status != StatusOK || confirmer.calls != 1 {
		t.Fatalf("first result = %#v, confirmation calls = %d", firstResult, confirmer.calls)
	}

	changed := &fakeSSHSession{fingerprint: "SHA256:changed", stdout: "Mem: 1000 200 100 0 700 800"}
	collector.Dialer = &fakeSSHConnector{session: changed}
	changedResult := collector.Run(context.Background(), RunRequest{Target: target, Credential: Credential{Username: "operator", Password: "secret"}})
	if changedResult.Status != StatusUnknown || changedResult.ErrorCode != ErrorCodeFingerprintChanged {
		t.Fatalf("changed fingerprint result = %#v, want UNKNOWN/FINGERPRINT_CHANGED", changedResult)
	}
	if len(changed.commands) != 0 {
		t.Fatal("changed fingerprint was allowed to execute a remote command")
	}
}

func TestLinuxTestConnectionUsesNamedCommandOnly(t *testing.T) {
	session := &fakeSSHSession{fingerprint: "SHA256:first", stdout: "Linux\n"}
	collector := NewLinuxCollector(&fakeSSHConnector{session: session}, NewMemoryFingerprintStore(), &fakeFingerprintConfirmer{accepted: true})
	connection := collector.TestConnection(context.Background(), RunRequest{
		Target:     Target{ID: "linux-1", Name: "LINUX-01", Host: "192.0.2.20", OS: "linux"},
		Credential: Credential{Username: "operator", Password: "secret"},
	})
	if connection.Status != StatusOK || len(session.commands) != 1 || session.commands[0] != "uname -s" {
		t.Fatalf("connection = %#v, commands = %#v", connection, session.commands)
	}
}

func TestLinuxTimeoutDoesNotReturnHealthy(t *testing.T) {
	session := &fakeSSHSession{fingerprint: "SHA256:first", err: errors.New("context deadline exceeded")}
	collector := NewLinuxCollector(&fakeSSHConnector{session: session}, NewMemoryFingerprintStore(), &fakeFingerprintConfirmer{accepted: true})
	result := collector.Run(context.Background(), RunRequest{Target: Target{ID: "linux-1", Name: "LINUX-01", Host: "192.0.2.20", OS: "linux"}, Credential: Credential{Username: "operator", Password: "secret"}})
	if result.Status != StatusUnknown {
		t.Fatalf("timeout-like result = %#v, want UNKNOWN", result)
	}
}
