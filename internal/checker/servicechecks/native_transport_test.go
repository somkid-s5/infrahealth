package servicechecks

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestPinnedSSHClientConfigUsesInputOnlyCredentials(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := ssh.FingerprintSHA256(signer.PublicKey())
	privateKeyBlock, err := ssh.MarshalPrivateKey(privateKey, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	config, err := newPinnedSSHClientConfig(fingerprint, Credential{Username: "readonly", PrivateKey: string(pem.EncodeToMemory(privateKeyBlock))})
	if err != nil {
		t.Fatal(err)
	}
	if config.User != "readonly" || len(config.Auth) != 1 || config.HostKeyCallback == nil {
		t.Fatalf("unexpected SSH config: %+v", config)
	}
	if err := config.HostKeyCallback("fixture", nil, signer.PublicKey()); err != nil {
		t.Fatalf("pinned host key rejected: %v", err)
	}
	otherPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherKey, err := ssh.NewPublicKey(otherPublic)
	if err != nil {
		t.Fatal(err)
	}
	if err := config.HostKeyCallback("fixture", nil, otherKey); !errors.Is(err, errSSHFingerprintMismatch) {
		t.Fatalf("host-key mismatch error = %v", err)
	}
}

func TestReadOnlyFactoriesFailClosedWithoutPinnedFingerprint(t *testing.T) {
	provider := CredentialProviderFunc(func(context.Context, CredentialRef) (Credential, error) {
		return Credential{Username: "readonly", Password: "not-for-output"}, nil
	})
	hostFactory := &ReadOnlySSHFactory{Credentials: provider}
	if _, err := hostFactory.Open(context.Background(), validHostTarget("host")); !strings.Contains(err.Error(), "pinned") {
		t.Fatalf("host factory error = %v, want pinned fingerprint failure", err)
	}
	inboundFactory := &ReadOnlySFTPFactory{Credentials: provider}
	if _, err := inboundFactory.Open(context.Background(), validInboundTarget("inbound")); !strings.Contains(err.Error(), "pinned") {
		t.Fatalf("SFTP factory error = %v, want pinned fingerprint failure", err)
	}
	if _, err := newPinnedSSHClientConfig("SHA256:fixture", Credential{Username: "readonly"}); !errors.Is(err, errSSHCredentialUnavailable) {
		t.Fatalf("missing auth error = %v", err)
	}
}

func TestSSHEndpointNormalizesOnlyHostAndPort(t *testing.T) {
	cases := map[string]string{
		"server.example.test":      "server.example.test:22",
		"server.example.test:2222": "server.example.test:2222",
		"[2001:db8::1]":            "[2001:db8::1]:22",
		"2001:db8::1":              "[2001:db8::1]:22",
	}
	for input, want := range cases {
		got, err := sshEndpoint(input)
		if err != nil || got != want {
			t.Errorf("sshEndpoint(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "server\n.example.test", "server:bad-port"} {
		if _, err := sshEndpoint(input); err == nil {
			t.Errorf("sshEndpoint(%q) accepted invalid input", input)
		}
	}
}

func TestReadOnlyTransportRejectsWritePathsAndArbitraryCommands(t *testing.T) {
	if _, ok := FixedSSHCommand(SSHOperation("rm -rf /")); ok {
		t.Fatal("arbitrary SSH command entered the fixed allowlist")
	}
	for _, remotePath := range []string{"relative/path", "/tmp/\x00bad", "/inbound/../outside", "/" + strings.Repeat("a", maxSFTPPathLength+1), ""} {
		if err := validateRemotePath(remotePath); !errors.Is(err, errSFTPPathInvalid) {
			t.Errorf("validateRemotePath(%q) = %v", remotePath, err)
		}
	}
	if err := validateRemotePath("/inbound/2026-09-11.csv"); err != nil {
		t.Fatalf("valid remote path rejected: %v", err)
	}
}

func TestNativeTransportOutputAndEntryBoundsAreDeterministic(t *testing.T) {
	output := &limitedBuffer{limit: 4}
	if _, err := output.Write([]byte("abcd")); err != nil {
		t.Fatal(err)
	}
	if _, err := output.Write([]byte("e")); err != nil || !output.exceeded {
		t.Fatalf("overflow error = %v exceeded=%v", err, output.exceeded)
	}
	if output.String() != "abcd" {
		t.Fatalf("bounded output = %q", output.String())
	}
	if got := boundedLimit(0, 10); got != 10 || boundedLimit(20*1024*1024, 10) != 16*1024*1024 {
		t.Fatalf("bounded limits were not clamped: %d", got)
	}
	if got := transportTimeout(context.Background()); got == nil || !strings.Contains(got.Error(), "canceled") {
		t.Fatalf("cancel error = %v", got)
	}
}

func TestCollectSFTPEntriesStopsBeforeRetainingAnOverflowEntry(t *testing.T) {
	var calls int
	entries, err := collectSFTPEntries(context.Background(), 2, func() (RemoteFile, error) {
		calls++
		return RemoteFile{Name: "entry"}, nil
	})
	if !errors.Is(err, errSFTPEntryLimit) {
		t.Fatalf("collectSFTPEntries() error = %v, want entry limit", err)
	}
	if entries != nil {
		t.Fatalf("overflow returned retained entries: %+v", entries)
	}
	if calls != 3 {
		t.Fatalf("entry reads = %d, want exactly max+1", calls)
	}

	calls = 0
	entries, err = collectSFTPEntries(context.Background(), 2, func() (RemoteFile, error) {
		calls++
		if calls == 3 {
			return RemoteFile{}, io.EOF
		}
		return RemoteFile{Name: "entry"}, nil
	})
	if err != nil || len(entries) != 2 {
		t.Fatalf("bounded successful listing = %+v, %v; want two entries", entries, err)
	}
}

func TestSFTPListFailureClassificationIsActionableAndDoesNotExposeServerText(t *testing.T) {
	for _, test := range []struct {
		status  uint32
		code    string
		message string
	}{
		{status: 2, code: "sftp_directory_missing", message: "was not found"},
		{status: 3, code: "sftp_permission_denied", message: "cannot list"},
	} {
		classified := classifySFTPListFailure(&sftpStatusFailure{code: test.status})
		if classified.code != test.code || !strings.Contains(classified.summary, test.message) {
			t.Errorf("status %d classification = %+v, want code %q and safe message containing %q", test.status, classified, test.code, test.message)
		}
		if strings.Contains(classified.Error(), "path") || strings.Contains(classified.Error(), "server text") {
			t.Errorf("classification exposed untrusted remote detail: %q", classified.Error())
		}
	}
	classified := classifySFTPListFailure(&sftpStageFailure{stage: "subsystem", err: errors.New("secret remote detail")})
	if classified.code != "sftp_subsystem_unavailable" || strings.Contains(classified.Error(), "secret remote detail") {
		t.Fatalf("subsystem classification = %+v, must be safe and specific", classified)
	}
	if classified = classifySFTPListFailure(errSFTPEntryLimit); classified.code != "sftp_entry_limit" || !strings.Contains(classified.summary, "65536") {
		t.Fatalf("entry-limit classification = %+v, want the bounded 65536-entry limit", classified)
	}
}

func TestSFTPConnectionFailureClassificationIsActionableAndSafe(t *testing.T) {
	cases := []struct {
		name string
		err  error
		code string
	}{
		{name: "credential", err: errSSHCredentialUnavailable, code: "sftp_credential_unavailable"},
		{name: "fingerprint required", err: errSSHFingerprintRequired, code: "sftp_host_key_pin_required"},
		{name: "fingerprint mismatch", err: errSSHFingerprintMismatch, code: "sftp_host_key_mismatch"},
		{name: "network", err: &sshStageFailure{stage: "network", err: errors.New("private address")}, code: "sftp_network_unavailable"},
		{name: "handshake", err: &sshStageFailure{stage: "handshake", err: errors.New("private account data")}, code: "sftp_ssh_handshake_failed"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			failure := classifySFTPConnectionFailure(testCase.err)
			if failure.code != testCase.code || strings.Contains(failure.Error(), "private") {
				t.Fatalf("safe connection failure = %+v, want code %q without remote details", failure, testCase.code)
			}
		})
	}
}

func TestSFTPDirectoryBoundsCanCoverLegacyInboundVolume(t *testing.T) {
	if defaultSFTPMaxFiles < 65536 {
		t.Fatalf("default SFTP entry bound = %d, does not cover large legacy inbound folders", defaultSFTPMaxFiles)
	}
	if maxSFTPEntryNameBytes != 255 {
		t.Fatalf("SFTP filename bound = %d, want filesystem-safe 255-byte limit", maxSFTPEntryNameBytes)
	}
}

func TestBoundedSFTPDirectoryReadsEntriesIncrementallyWithMetadata(t *testing.T) {
	attrs := appendSFTPUint32(nil, 0x9)
	attrs = appendSFTPUint64(attrs, 42)
	attrs = appendSFTPUint32(attrs, 10)
	attrs = appendSFTPUint32(attrs, 20)
	packet := appendSFTPString(nil, "report.csv")
	packet = appendSFTPString(packet, "report.csv longname")
	packet = append(packet, attrs...)
	directory := &boundedSFTPDirectory{folder: "/inbound", pending: packet, pendingEntries: 1}

	entry, err := directory.next()
	if err != nil {
		t.Fatalf("next() error = %v", err)
	}
	if entry.Name != "report.csv" || entry.Path != "/inbound/report.csv" || entry.Size != 42 || !entry.ModTime.Equal(time.Unix(20, 0)) {
		t.Fatalf("entry = %+v, want preserved name/path/size/modtime", entry)
	}

	if _, _, err := readSFTPPacket(bytes.NewReader(append([]byte{0x00, 0x10, 0x00, 0x01}, make([]byte, 0x100001)...))); err == nil {
		t.Fatal("oversized SFTP packet was accepted")
	}
}

func TestReadOnlySSHFactoryRunsPinnedFixedOperation(t *testing.T) {
	serverAddress, fingerprint, stop := startFixtureSSHServer(t, "MemTotal: 1024 kB\nMemAvailable: 768 kB\n")
	t.Cleanup(stop)

	target := validHostTarget("native-host")
	target.Address = serverAddress
	target.PinnedSSHFingerprint = fingerprint
	target.Timeout = time.Second
	provider := CredentialProviderFunc(func(_ context.Context, ref CredentialRef) (Credential, error) {
		if ref.ProfileID != target.CredentialProfileID {
			t.Fatalf("unexpected credential profile %q", ref.ProfileID)
		}
		return Credential{Username: "readonly", Password: "fixture-password"}, nil
	})

	client, err := NewReadOnlySSHFactory(provider).Open(context.Background(), target)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer closeReadOnlyClient(client)
	output, err := client.Run(context.Background(), SSHHostMemory)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if output != "MemTotal: 1024 kB\nMemAvailable: 768 kB\n" {
		t.Fatalf("Run() output = %q", output)
	}
	if _, err := client.Run(context.Background(), SSHOperation("arbitrary")); err == nil {
		t.Fatal("arbitrary SSH operation was accepted")
	}
}

func TestReadOnlySFTPFactoryDefersSFTPSubsystemUntilMetadataIsNeeded(t *testing.T) {
	serverAddress, fingerprint, stop := startFixtureSSHServer(t, "not-used")
	t.Cleanup(stop)
	target := validInboundTarget("native-inbound")
	target.Host = serverAddress
	target.PinnedSSHFingerprint = fingerprint
	provider := CredentialProviderFunc(func(_ context.Context, ref CredentialRef) (Credential, error) {
		if ref.ProfileID != target.CredentialProfileID {
			t.Fatalf("unexpected credential profile %q", ref.ProfileID)
		}
		return Credential{Username: "readonly", Password: "fixture-password"}, nil
	})

	client, err := NewReadOnlySFTPFactory(provider).Open(context.Background(), target)
	if err != nil {
		t.Fatalf("Open() should establish SSH without opening an SFTP subsystem: %v", err)
	}
	closeReadOnlyClient(client)
}

func TestReadOnlySSHFactoryRejectsPinnedFingerprintMismatch(t *testing.T) {
	serverAddress, _, stop := startFixtureSSHServer(t, "not-used")
	t.Cleanup(stop)
	target := validHostTarget("native-host")
	target.Address = serverAddress
	target.PinnedSSHFingerprint = "SHA256:not-the-fixture-key"
	provider := CredentialProviderFunc(func(context.Context, CredentialRef) (Credential, error) {
		return Credential{Username: "readonly", Password: "fixture-password"}, nil
	})
	if _, err := NewReadOnlySSHFactory(provider).Open(context.Background(), target); err == nil || strings.Contains(err.Error(), "fixture-password") {
		t.Fatalf("fingerprint mismatch error = %v", err)
	}
}

func startFixtureSSHServer(t *testing.T, output string) (string, string, func()) {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	serverConfig := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if conn.User() != "readonly" || string(password) != "fixture-password" {
				return nil, errors.New("fixture authentication failed")
			}
			return nil, nil
		},
	}
	serverConfig.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	go func() {
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				select {
				case <-stop:
					return
				default:
				}
				return
			}
			go serveFixtureSSHConnection(connection, serverConfig, output)
		}
	}()
	return listener.Addr().String(), ssh.FingerprintSHA256(signer.PublicKey()), func() {
		close(stop)
		_ = listener.Close()
	}
}

func serveFixtureSSHConnection(connection net.Conn, config *ssh.ServerConfig, output string) {
	serverConnection, channels, requests, err := ssh.NewServerConn(connection, config)
	if err != nil {
		_ = connection.Close()
		return
	}
	go ssh.DiscardRequests(requests)
	for newChannel := range channels {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(ssh.UnknownChannelType, "fixture only accepts sessions")
			continue
		}
		channel, channelRequests, acceptErr := newChannel.Accept()
		if acceptErr != nil {
			continue
		}
		go func() {
			defer channel.Close()
			for request := range channelRequests {
				if request.Type != "exec" {
					_ = request.Reply(false, nil)
					continue
				}
				_ = request.Reply(true, nil)
				_, _ = channel.Write([]byte(output))
				_, _ = channel.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
				return
			}
		}()
	}
	_ = serverConnection.Close()
}
