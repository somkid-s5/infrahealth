package checkerbridge

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/checker/oracle"
	"golang.org/x/crypto/ssh"
)

const (
	oracleSSHDefaultPort          = 22
	oracleSSHDefaultTimeout       = 30 * time.Second
	oracleSSHMaxOutput            = 64 * 1024
	oracleSSHMaxPathLength        = 4096
	oracleSSHFilesystemCommand    = "df -P -- "
	oracleSSHAllFilesystemCommand = "df -P -k"
)

var (
	errOracleSSHCredential  = errors.New("Oracle SSH credential material is unavailable")
	errOracleSSHFingerprint = errors.New("Oracle SSH host fingerprint did not match the configured pin")
	errOracleSSHOutputLimit = errors.New("Oracle SSH filesystem output exceeded the configured limit")
	errOracleSSHPath        = errors.New("Oracle filesystem path is invalid")
)

// nativeOracleSSHConnector is deliberately narrower than a general SSH
// client. It can open a session only for the Oracle checker’s one fixed,
// read-only filesystem operation.
type nativeOracleSSHConnector struct {
	maxOutput int
	timeout   time.Duration
}

// NewOracleSSHConnector returns the production pure-Go Oracle filesystem
// connector. It never invokes a local SSH binary and never accepts a command
// string from configuration.
func NewOracleSSHConnector() oracle.FixedSSHConnector {
	return &nativeOracleSSHConnector{maxOutput: oracleSSHMaxOutput, timeout: oracleSSHDefaultTimeout}
}

// NewNativeOracleSSHConnector is an explicit name for callers and tests that
// need to distinguish this transport from injected test connectors.
func NewNativeOracleSSHConnector() oracle.FixedSSHConnector { return NewOracleSSHConnector() }

func newOracleSSHConnector() oracle.FixedSSHConnector { return NewOracleSSHConnector() }

func (c *nativeOracleSSHConnector) ConnectFixed(ctx context.Context, config oracle.SSHConfig, credential oracle.SSHCredential) (oracle.FixedSSHSession, error) {
	if c == nil {
		return nil, oracle.ProbeError{Kind: oracle.ErrorUnavailable, Err: errors.New("Oracle SSH connector is unavailable")}
	}
	if strings.TrimSpace(config.Host) == "" || config.Port < 1 || config.Port > 65535 {
		return nil, oracle.ProbeError{Kind: oracle.ErrorUnavailable, Err: errors.New("Oracle SSH endpoint is invalid")}
	}
	if strings.TrimSpace(config.PinnedFingerprint) == "" {
		return nil, oracle.ProbeError{Kind: oracle.ErrorFingerprint, Err: errors.New("Oracle SSH host fingerprint pin is required")}
	}
	if err := validateOracleSSHCredential(credential); err != nil {
		return nil, oracle.ProbeError{Kind: oracle.ErrorAuthentication, Err: errOracleSSHCredential}
	}
	clientConfig, err := oracleSSHClientConfig(config.PinnedFingerprint, credential)
	if err != nil {
		return nil, err
	}

	operationCtx, cancel := boundedOracleSSHContext(ctx, c.timeout)
	defer cancel()
	endpoint := net.JoinHostPort(strings.TrimSpace(config.Host), strconv.Itoa(config.Port))
	dialer := &net.Dialer{}
	connection, err := dialer.DialContext(operationCtx, "tcp", endpoint)
	if err != nil {
		return nil, oracleSSHTransportError(operationCtx, oracle.ErrorUnavailable, "Oracle SSH connection failed")
	}
	if deadline, ok := operationCtx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	sshConnection, channels, requests, err := ssh.NewClientConn(connection, endpoint, clientConfig)
	if err != nil {
		_ = connection.Close()
		if errors.Is(operationCtx.Err(), context.DeadlineExceeded) {
			return nil, oracle.ProbeError{Kind: oracle.ErrorTimeout, Err: errors.New("Oracle SSH connection timed out")}
		}
		if errors.Is(operationCtx.Err(), context.Canceled) {
			return nil, oracle.ProbeError{Kind: oracle.ErrorCancelled, Err: errors.New("Oracle SSH connection was canceled")}
		}
		// Host-key callback and authentication errors are intentionally mapped
		// without returning driver text or credential-shaped data.
		if strings.Contains(strings.ToLower(err.Error()), "fingerprint") || strings.Contains(strings.ToLower(err.Error()), "host key") {
			return nil, oracle.ProbeError{Kind: oracle.ErrorFingerprint, Err: errOracleSSHFingerprint}
		}
		if strings.Contains(strings.ToLower(err.Error()), "auth") || strings.Contains(strings.ToLower(err.Error()), "permission") {
			return nil, oracle.ProbeError{Kind: oracle.ErrorAuthentication, Err: errors.New("Oracle SSH authentication failed")}
		}
		return nil, oracle.ProbeError{Kind: oracle.ErrorUnavailable, Err: errors.New("Oracle SSH handshake failed")}
	}
	_ = connection.SetDeadline(time.Time{})
	return &nativeOracleSSHSession{client: ssh.NewClient(sshConnection, channels, requests), maxOutput: boundedOracleSSHOutput(c.maxOutput), timeout: c.timeout}, nil
}

type nativeOracleSSHSession struct {
	client    *ssh.Client
	maxOutput int
	timeout   time.Duration
}

func (s *nativeOracleSSHSession) RunFixed(ctx context.Context, command oracle.FixedSSHCommand, path string) (string, error) {
	if s == nil || s.client == nil {
		return "", oracle.ProbeError{Kind: oracle.ErrorUnavailable, Err: errors.New("Oracle SSH fixed operation is unavailable")}
	}
	var commandLine string
	switch command {
	case oracle.FixedFilesystemUsage:
		if err := validateOracleFilesystemPath(path); err != nil {
			return "", oracle.ProbeError{Kind: oracle.ErrorParse, Err: errOracleSSHPath}
		}
		commandLine = oracleSSHFilesystemCommand + shellQuoteOraclePath(path)
	case oracle.FixedFilesystemUsageAll:
		if path != "" {
			return "", oracle.ProbeError{Kind: oracle.ErrorParse, Err: errOracleSSHPath}
		}
		commandLine = oracleSSHAllFilesystemCommand
	default:
		return "", oracle.ProbeError{Kind: oracle.ErrorUnavailable, Err: errors.New("Oracle SSH fixed operation is unavailable")}
	}
	operationCtx, cancel := boundedOracleSSHContext(ctx, s.timeout)
	defer cancel()
	session, err := s.client.NewSession()
	if err != nil {
		return "", oracle.ProbeError{Kind: oracle.ErrorUnavailable, Err: errors.New("Oracle SSH read-only session could not be created")}
	}
	defer session.Close()
	output := &boundedOracleSSHOutputBuffer{limit: s.maxOutput}
	session.Stdout = output
	session.Stderr = io.Discard
	if err := session.Start(commandLine); err != nil {
		return "", oracle.ProbeError{Kind: oracle.ErrorUnavailable, Err: errors.New("Oracle filesystem operation could not be started")}
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case <-operationCtx.Done():
		_ = session.Close()
		return "", oracleSSHTransportError(operationCtx, oracle.ErrorTimeout, "Oracle filesystem operation timed out")
	case err := <-done:
		if output.exceeded {
			return "", oracle.ProbeError{Kind: oracle.ErrorUnavailable, Err: errOracleSSHOutputLimit}
		}
		if err != nil {
			return "", oracle.ProbeError{Kind: oracle.ErrorUnavailable, Err: errors.New("Oracle filesystem operation failed")}
		}
		return output.String(), nil
	}
}

func (s *nativeOracleSSHSession) Close() error {
	if s == nil || s.client == nil {
		return nil
	}
	return s.client.Close()
}

func oracleSSHClientConfig(fingerprint string, credential oracle.SSHCredential) (*ssh.ClientConfig, error) {
	if err := validateOracleSSHCredential(credential); err != nil {
		return nil, oracle.ProbeError{Kind: oracle.ErrorAuthentication, Err: errOracleSSHCredential}
	}
	authMethods := make([]ssh.AuthMethod, 0, 2)
	if len(credential.PrivateKey) > 0 {
		signer, err := ssh.ParsePrivateKey(credential.PrivateKey)
		if err != nil {
			return nil, oracle.ProbeError{Kind: oracle.ErrorAuthentication, Err: errors.New("Oracle SSH private-key credential is invalid")}
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}
	if credential.Password != "" {
		authMethods = append(authMethods, ssh.Password(credential.Password))
	}
	pinned := strings.TrimSpace(fingerprint)
	return &ssh.ClientConfig{
		User: credential.Username,
		Auth: authMethods,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			actual := ssh.FingerprintSHA256(key)
			if subtle.ConstantTimeCompare([]byte(actual), []byte(pinned)) != 1 {
				return errOracleSSHFingerprint
			}
			return nil
		},
		Timeout: oracleSSHDefaultTimeout,
	}, nil
}

func validateOracleSSHCredential(credential oracle.SSHCredential) error {
	if strings.TrimSpace(credential.Username) == "" || (credential.Password == "" && len(credential.PrivateKey) == 0) {
		return errOracleSSHCredential
	}
	return nil
}

func validateOracleFilesystemPath(value string) error {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > oracleSSHMaxPathLength || !strings.HasPrefix(value, "/") || strings.ContainsRune(value, '\x00') || strings.ContainsAny(value, "\r\n\t\"';&|$`") {
		return errOracleSSHPath
	}
	for _, part := range strings.Split(value, "/") {
		if part == ".." {
			return errOracleSSHPath
		}
	}
	return nil
}

func shellQuoteOraclePath(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func boundedOracleSSHContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 || timeout > oracleSSHDefaultTimeout {
		timeout = oracleSSHDefaultTimeout
	}
	return context.WithTimeout(parent, timeout)
}

func boundedOracleSSHOutput(limit int) int {
	if limit <= 0 || limit > 16*1024*1024 {
		return oracleSSHMaxOutput
	}
	return limit
}

func oracleSSHTransportError(ctx context.Context, fallback oracle.ErrorKind, message string) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return oracle.ProbeError{Kind: oracle.ErrorTimeout, Err: errors.New(message)}
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return oracle.ProbeError{Kind: oracle.ErrorCancelled, Err: errors.New("Oracle SSH operation was canceled")}
	}
	return oracle.ProbeError{Kind: fallback, Err: errors.New(message)}
}

type boundedOracleSSHOutputBuffer struct {
	bytes.Buffer
	limit    int
	exceeded bool
}

func (b *boundedOracleSSHOutputBuffer) Write(value []byte) (int, error) {
	remaining := b.limit - b.Len()
	if remaining <= 0 {
		b.exceeded = true
		return len(value), nil
	}
	if len(value) > remaining {
		_, _ = b.Buffer.Write(value[:remaining])
		b.exceeded = true
		return len(value), nil
	}
	return b.Buffer.Write(value)
}
