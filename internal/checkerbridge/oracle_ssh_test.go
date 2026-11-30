package checkerbridge

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/checker/oracle"
	"golang.org/x/crypto/ssh"
)

func TestNativeOracleSSHRunsOnlyFixedFilesystemOperation(t *testing.T) {
	address, fingerprint, commands, stop := startOracleFixtureSSHServer(t, "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/u01 1048576 524288 524288 50% /u01\n")
	defer stop()
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	var port int
	if _, err := fmt.Sscanf(portText, "%d", &port); err != nil {
		t.Fatal(err)
	}
	connector := NewNativeOracleSSHConnector()
	session, err := connector.ConnectFixed(context.Background(), oracle.SSHConfig{Host: host, Port: port, PinnedFingerprint: fingerprint}, oracle.SSHCredential{Username: "readonly", Password: "fixture-password"})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	output, err := session.RunFixed(context.Background(), oracle.FixedFilesystemUsage, "/u01")
	if err != nil || !strings.Contains(output, "/u01") {
		t.Fatalf("filesystem output = %q, err = %v", output, err)
	}
	if len(*commands) != 1 || (*commands)[0] != "df -P -- '/u01'" {
		t.Fatalf("remote commands = %q, want only fixed df operation", *commands)
	}
	if _, err := session.RunFixed(context.Background(), oracle.FixedSSHCommand("rm -rf /"), "/u01"); err == nil {
		t.Fatal("arbitrary SSH command was accepted")
	}
	if _, err := session.RunFixed(context.Background(), oracle.FixedFilesystemUsage, "/u01; touch /tmp/pwned"); err == nil {
		t.Fatal("unvalidated filesystem path was accepted")
	}
}

func TestNativeOracleSSHRequiresPinnedFingerprintAndSupportsPrivateKeyMaterial(t *testing.T) {
	if _, err := NewNativeOracleSSHConnector().ConnectFixed(context.Background(), oracle.SSHConfig{Host: "127.0.0.1", Port: 22}, oracle.SSHCredential{Username: "readonly", Password: "secret"}); err == nil {
		t.Fatal("unpinned SSH connection was allowed")
	}
	hostKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := ssh.MarshalPrivateKey(hostKey, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	config, err := oracleSSHClientConfig("SHA256:fixture", oracle.SSHCredential{Username: "readonly", PrivateKey: pem.EncodeToMemory(privateKey)})
	if err != nil {
		t.Fatal(err)
	}
	if config.User != "readonly" || len(config.Auth) != 1 || config.HostKeyCallback == nil {
		t.Fatalf("private-key SSH config = %#v", config)
	}
}

func TestNativeOracleSSHBoundsOutputAndHonorsCancellation(t *testing.T) {
	connector := &nativeOracleSSHConnector{maxOutput: 8, timeout: 50 * time.Millisecond}
	if boundedOracleSSHOutput(0) != oracleSSHMaxOutput || boundedOracleSSHOutput(17*1024*1024) != oracleSSHMaxOutput {
		t.Fatal("SSH output bound was not applied")
	}
	buffer := &boundedOracleSSHOutputBuffer{limit: 4}
	if _, err := buffer.Write([]byte("12345")); err != nil || !buffer.exceeded || buffer.String() != "1234" {
		t.Fatalf("bounded output = %q, exceeded=%v, err=%v", buffer.String(), buffer.exceeded, err)
	}
	var probe oracle.ProbeError
	if err := func() error {
		_, connectErr := connector.ConnectFixed(context.Background(), oracle.SSHConfig{Host: "127.0.0.1", Port: 1, PinnedFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}, oracle.SSHCredential{})
		return connectErr
	}(); err == nil || !errors.As(err, &probe) {
		t.Fatal("missing credential was not classified as a sanitized probe error")
	}
}

func startOracleFixtureSSHServer(t *testing.T, output string) (string, string, *[]string, func()) {
	t.Helper()
	hostKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	serverConfig := &ssh.ServerConfig{PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
		if conn.User() == "readonly" && string(password) == "fixture-password" {
			return nil, nil
		}
		return nil, errors.New("authentication rejected")
	}}
	serverConfig.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	commands := make([]string, 0, 1)
	go func() {
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go serveOracleFixtureSSHConnection(connection, serverConfig, output, &commands)
		}
	}()
	return listener.Addr().String(), ssh.FingerprintSHA256(signer.PublicKey()), &commands, func() { _ = listener.Close() }
}

func serveOracleFixtureSSHConnection(connection net.Conn, config *ssh.ServerConfig, output string, commands *[]string) {
	serverConnection, channels, requests, err := ssh.NewServerConn(connection, config)
	if err != nil {
		_ = connection.Close()
		return
	}
	go ssh.DiscardRequests(requests)
	for newChannel := range channels {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		channel, requests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer channel.Close()
			for request := range requests {
				switch request.Type {
				case "exec":
					var payload struct{ Command string }
					if err := ssh.Unmarshal(request.Payload, &payload); err != nil {
						_ = request.Reply(false, nil)
						continue
					}
					*commands = append(*commands, payload.Command)
					_ = request.Reply(true, nil)
					_, _ = channel.Write([]byte(output))
					_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ ExitStatus uint32 }{0}))
					return
				default:
					_ = request.Reply(false, nil)
				}
			}
		}()
	}
	_ = serverConnection.Close()
}
