package oracle

import (
	"context"
	"testing"
)

func TestFixedSSHAdapterPassesPinnedPortAndFixedFilesystemOperations(t *testing.T) {
	connector := &fakeFixedSSHConnector{session: &fakeFixedSSHSession{}}
	adapter := FixedSSHAdapter{Connector: connector}
	config := SSHConfig{Host: "db01.example.internal", Port: 2222, CredentialProfileID: "ssh-profile", PinnedFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}
	session, err := adapter.Connect(context.Background(), config, SSHCredential{Username: "ssh-user", Password: "not-in-result"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.ReadFilesystem(context.Background(), "/u01"); err != nil {
		t.Fatal(err)
	}
	if connector.session.command != FixedFilesystemUsage || connector.session.path != "/u01" {
		t.Fatalf("adapter exposed an unexpected SSH operation: command=%q path=%q", connector.session.command, connector.session.path)
	}
	if _, ok := session.(AllFilesystemSSHSession); !ok {
		t.Fatal("fixed SSH adapter does not expose legacy all-filesystems collection")
	}
	if _, err := session.(AllFilesystemSSHSession).ReadAllFilesystems(context.Background()); err != nil {
		t.Fatal(err)
	}
	if connector.config.Port != 2222 || connector.config.PinnedFingerprint != config.PinnedFingerprint {
		t.Fatalf("pinned SSH port or fingerprint was not passed to the adapter: %+v", connector.config)
	}
	if connector.session.command != FixedFilesystemUsageAll || connector.session.path != "" {
		t.Fatalf("adapter did not use the fixed all-filesystems operation: command=%q path=%q", connector.session.command, connector.session.path)
	}
}

type fakeFixedSSHConnector struct {
	config  SSHConfig
	session *fakeFixedSSHSession
}

func (f *fakeFixedSSHConnector) ConnectFixed(_ context.Context, config SSHConfig, _ SSHCredential) (FixedSSHSession, error) {
	f.config = config
	return f.session, nil
}

type fakeFixedSSHSession struct {
	command FixedSSHCommand
	path    string
}

func (f *fakeFixedSSHSession) RunFixed(_ context.Context, command FixedSSHCommand, path string) (string, error) {
	f.command = command
	f.path = path
	return "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/u01 1024 512 512 50% /u01", nil
}
func (f *fakeFixedSSHSession) Close() error { return nil }
