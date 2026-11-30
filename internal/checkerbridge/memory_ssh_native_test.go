package checkerbridge

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/checker/memory"
	"golang.org/x/crypto/ssh"
)

func TestNativeMemorySSHAllowlistAndFingerprintValidation(t *testing.T) {
	if allowedMemorySSHCommand("free -b") == false || allowedMemorySSHCommand("uname -s") == false {
		t.Fatal("fixed Linux memory commands were not accepted")
	}
	for _, command := range []string{"free -b; id", "uname -s ", "rm -rf /", ""} {
		if allowedMemorySSHCommand(command) {
			t.Fatalf("arbitrary command %q entered the allowlist", command)
		}
	}

	dialer := newNativeMemorySSHDialer()
	_, err := dialer.Dial(context.Background(), memory.SSHDialRequest{Host: "127.0.0.1", Username: "readonly", Password: "password"})
	if !errors.Is(err, memory.ErrFingerprintRequired) {
		t.Fatalf("missing fingerprint error = %v, want fingerprint-required", err)
	}
	_, err = dialer.Dial(context.Background(), memory.SSHDialRequest{Host: "127.0.0.1", Username: "readonly", Password: "password", ExpectedFingerprint: "md5:bad"})
	if err == nil || strings.Contains(err.Error(), "password") {
		t.Fatalf("invalid fingerprint error = %v, want sanitized failure", err)
	}
}

func TestNativeMemorySSHPasswordPrivateKeyPinAndBounds(t *testing.T) {
	_, serverKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serverSigner, err := ssh.NewSignerFromKey(serverKey)
	if err != nil {
		t.Fatal(err)
	}

	_, clientPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientSigner, err := ssh.NewSignerFromKey(clientPrivate)
	if err != nil {
		t.Fatal(err)
	}
	server := startMemoryFixtureSSHServer(t, serverSigner, clientSigner.PublicKey(), 0, map[string]string{
		"free -b":  "              total        used        free      shared  buff/cache   available\nMem: 1000 200 100 0 99 700\n",
		"uname -s": "Linux\n",
	})

	dialer := newNativeMemorySSHDialer()
	request := memory.SSHDialRequest{Host: server.address, Username: "readonly", Password: "fixture-password", ExpectedFingerprint: server.fingerprint, Timeout: time.Second}
	session, err := dialer.Dial(context.Background(), request)
	if err != nil {
		t.Fatalf("password Dial() error = %v", err)
	}
	stdout, stderr, err := session.Run(context.Background(), "uname -s", 64)
	if err != nil || stdout != "Linux\n" || stderr != "" {
		t.Fatalf("uname result = stdout=%q stderr=%q err=%v", stdout, stderr, err)
	}
	if _, _, err := session.Run(context.Background(), "id", 64); err == nil {
		t.Fatal("arbitrary SSH command was accepted")
	}
	buffer := &boundedMemorySSHBuffer{limit: 8}
	_, _ = buffer.Write([]byte("0123456789"))
	if !buffer.exceeded || buffer.String() != "01234567" {
		t.Fatalf("bounded buffer = %q exceeded=%v", buffer.String(), buffer.exceeded)
	}
	if boundedStdout, boundedStderr, err := session.Run(context.Background(), "free -b", 8); !errors.Is(err, memory.ErrOutputLimit) {
		t.Fatalf("bounded free output = stdout=%q stderr=%q err=%v, want output-limit", boundedStdout, boundedStderr, err)
	}
	_ = session.Close()

	_, err = dialer.Dial(context.Background(), memory.SSHDialRequest{
		Host:                server.address,
		Username:            "readonly",
		PrivateKey:          "not-a-private-key",
		ExpectedFingerprint: server.fingerprint,
		Timeout:             time.Second,
	})
	if err == nil || !strings.Contains(err.Error(), "authentication") {
		t.Fatalf("invalid private-key input error = %v, want sanitized authentication failure", err)
	}

	privatePEMBlock, err := ssh.MarshalPrivateKey(clientPrivate, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	privateSession, err := dialer.Dial(context.Background(), memory.SSHDialRequest{
		Host:                server.address,
		Username:            "readonly",
		PrivateKey:          string(pem.EncodeToMemory(privatePEMBlock)),
		ExpectedFingerprint: server.fingerprint,
		Timeout:             time.Second,
	})
	if err != nil {
		t.Fatalf("private-key Dial() error = %v", err)
	}
	_, _, err = privateSession.Run(context.Background(), "uname -s", 64)
	if err != nil {
		t.Fatalf("private-key Run() error = %v", err)
	}
	_ = privateSession.Close()
}

func TestNativeMemorySSHRejectsPinnedFingerprintMismatchAndHonorsCancellation(t *testing.T) {
	_, serverKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serverSigner, err := ssh.NewSignerFromKey(serverKey)
	if err != nil {
		t.Fatal(err)
	}
	server := startMemoryFixtureSSHServer(t, serverSigner, nil, 0, map[string]string{"free -b": "Mem: 1000 200 100 0 99 700\n"})
	dialer := newNativeMemorySSHDialer()
	_, err = dialer.Dial(context.Background(), memory.SSHDialRequest{Host: server.address, Username: "readonly", Password: "fixture-password", ExpectedFingerprint: "SHA256:not-the-server", Timeout: time.Second})
	var mismatch *memory.FingerprintMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("mismatch error = %v, want fingerprint mismatch", err)
	}

	slowServer := startMemoryFixtureSSHServer(t, serverSigner, nil, 100*time.Millisecond, map[string]string{"free -b": "Mem: 1000 200 100 0 99 700\n"})
	session, err := dialer.Dial(context.Background(), memory.SSHDialRequest{Host: slowServer.address, Username: "readonly", Password: "fixture-password", ExpectedFingerprint: slowServer.fingerprint, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	_, _, err = session.Run(ctx, "free -b", 64)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled Run() error = %v, want deadline exceeded", err)
	}
	_ = session.Close()
}

// A dependency update must preserve pinned access to existing legacy hosts.
func TestNativeMemorySSHLegacyPinnedHost(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	legacySigner, err := ssh.NewSignerWithAlgorithms(signer.(ssh.AlgorithmSigner), []string{ssh.KeyAlgoRSA})
	if err != nil {
		t.Fatal(err)
	}
	server := startMemoryFixtureSSHServer(t, legacySigner, nil, 0, map[string]string{"uname -s": "Linux\n"}, func(config *ssh.ServerConfig) {
		config.KeyExchanges = []string{"diffie-hellman-group14-sha1"}
	})
	request := memory.SSHDialRequest{Host: server.address, Username: "readonly", Password: "fixture-password", ExpectedFingerprint: server.fingerprint, Timeout: 2 * time.Second}
	session, err := newNativeMemorySSHDialer().Dial(context.Background(), request)
	if err != nil {
		t.Fatalf("pinned legacy host handshake failed: %v", err)
	}
	defer session.Close()
	stdout, _, err := session.Run(context.Background(), "uname -s", 64)
	if err != nil || stdout != "Linux\n" {
		t.Fatalf("legacy fixed command result = %q, %v", stdout, err)
	}
	request.ExpectedFingerprint = "SHA256:wrong-host"
	_, err = newNativeMemorySSHDialer().Dial(context.Background(), request)
	var mismatch *memory.FingerprintMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("legacy host bypassed pin validation: %v", err)
	}
}

type memoryFixtureSSHServer struct {
	address     string
	fingerprint string
}

func startMemoryFixtureSSHServer(t *testing.T, hostSigner ssh.Signer, clientKey ssh.PublicKey, delay time.Duration, outputs map[string]string, configure ...func(*ssh.ServerConfig)) memoryFixtureSSHServer {
	t.Helper()
	config := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if conn.User() != "readonly" || string(password) != "fixture-password" {
				return nil, errors.New("fixture authentication failed")
			}
			return nil, nil
		},
	}
	if clientKey != nil {
		config.PublicKeyCallback = func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if conn.User() != "readonly" || !bytesEqual(key.Marshal(), clientKey.Marshal()) {
				return nil, errors.New("fixture public-key authentication failed")
			}
			return nil, nil
		}
	}
	for _, configureServer := range configure {
		configureServer(config)
	}
	config.AddHostKey(hostSigner)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go serveMemoryFixtureSSHConnection(connection, config, delay, outputs)
		}
	}()
	return memoryFixtureSSHServer{address: listener.Addr().String(), fingerprint: ssh.FingerprintSHA256(hostSigner.PublicKey())}
}

func serveMemoryFixtureSSHConnection(connection net.Conn, config *ssh.ServerConfig, delay time.Duration, outputs map[string]string) {
	serverConnection, channels, requests, err := ssh.NewServerConn(connection, config)
	if err != nil {
		_ = connection.Close()
		return
	}
	go ssh.DiscardRequests(requests)
	for newChannel := range channels {
		channel, requests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer channel.Close()
			for request := range requests {
				if request.Type != "exec" {
					_ = request.Reply(false, nil)
					continue
				}
				var payload struct{ Command string }
				if err := ssh.Unmarshal(request.Payload, &payload); err != nil {
					_ = request.Reply(false, nil)
					return
				}
				_ = request.Reply(true, nil)
				if delay > 0 {
					time.Sleep(delay)
				}
				_, _ = channel.Write([]byte(outputs[payload.Command]))
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ ExitStatus uint32 }{0}))
				return
			}
		}()
	}
	_ = serverConnection.Close()
}

func bytesEqual(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
