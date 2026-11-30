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

	"github.com/infrahealth/desktop/internal/checker/memory"
	"golang.org/x/crypto/ssh"
)

const (
	defaultMemorySSHTimeout = memory.DefaultTimeout
	maxMemorySSHOutput      = 4 * 1024 * 1024
)

var (
	errMemorySSHTransport   = errors.New("SSH memory transport failed")
	errMemorySSHAuth        = errors.New("SSH memory authentication failed")
	errMemorySSHCommand     = errors.New("SSH memory command failed")
	errMemorySSHOutputLimit = memory.ErrOutputLimit
	errMemorySSHFingerprint = errors.New("SSH host fingerprint is invalid")
)

// nativeMemorySSHDialer is intentionally a narrow adapter for the memory
// collector. It has no shell or process-execution surface: only the two
// commands fixed by the memory contract can reach an SSH exec channel.
type nativeMemorySSHDialer struct {
	MaxOutputBytes int
}

func newNativeMemorySSHDialer() *nativeMemorySSHDialer {
	return &nativeMemorySSHDialer{MaxOutputBytes: memory.DefaultMaxOutputBytes}
}

func (d *nativeMemorySSHDialer) Dial(ctx context.Context, request memory.SSHDialRequest) (memory.SSHSession, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	operation, cancel := memorySSHOperationContext(ctx, request.Timeout)
	defer cancel()

	expected, err := normalizeMemorySSHFingerprint(request.ExpectedFingerprint)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.Username) == "" {
		return nil, errMemorySSHAuth
	}

	authMethods, err := memorySSHAuthMethods(request)
	if err != nil {
		return nil, err
	}
	endpoint, err := memorySSHEndpoint(request.Host, request.Port)
	if err != nil {
		return nil, errMemorySSHTransport
	}

	var presented string
	config := &ssh.ClientConfig{
		User:    request.Username,
		Auth:    authMethods,
		Timeout: memorySSHRemainingTimeout(operation),
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			presented = ssh.FingerprintSHA256(key)
			if !memorySSHFingerprintMatch(expected, presented) {
				return &memory.FingerprintMismatchError{Expected: expected, Presented: presented}
			}
			return nil
		},
	}

	connection, err := (&net.Dialer{}).DialContext(operation, "tcp", endpoint)
	if err != nil {
		return nil, memorySSHContextOr(err, operation, errMemorySSHTransport)
	}
	if deadline, ok := operation.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	clientConnection, channels, requests, err := ssh.NewClientConn(connection, endpoint, config)
	if err != nil {
		_ = connection.Close()
		return nil, memorySSHHandshakeError(err, expected, presented, operation)
	}
	_ = connection.SetDeadline(time.Time{})

	return &nativeMemorySSHSession{
		client:      ssh.NewClient(clientConnection, channels, requests),
		fingerprint: presented,
		maxOutput:   boundedMemorySSHOutput(d.MaxOutputBytes),
	}, nil
}

type nativeMemorySSHSession struct {
	client      *ssh.Client
	fingerprint string
	maxOutput   int
}

func (s *nativeMemorySSHSession) Fingerprint() string {
	if s == nil {
		return ""
	}
	return s.fingerprint
}

func (s *nativeMemorySSHSession) Run(ctx context.Context, command string, limit int) (string, string, error) {
	if s == nil || s.client == nil {
		return "", "", errMemorySSHTransport
	}
	if !allowedMemorySSHCommand(command) {
		return "", "", errMemorySSHCommand
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if limit <= 0 || limit > maxMemorySSHOutput {
		limit = s.maxOutput
	}
	stdout := &boundedMemorySSHBuffer{limit: limit}
	stderr := &boundedMemorySSHBuffer{limit: limit}
	session, err := s.client.NewSession()
	if err != nil {
		return "", "", errMemorySSHTransport
	}
	defer session.Close()
	session.Stdout = stdout
	session.Stderr = stderr
	if err := session.Start(command); err != nil {
		return "", "", errMemorySSHCommand
	}

	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case <-ctx.Done():
		_ = session.Close()
		_ = s.client.Close()
		return "", "", ctx.Err()
	case waitErr := <-done:
		if stdout.exceeded || stderr.exceeded {
			return stdout.String(), stderr.String(), errMemorySSHOutputLimit
		}
		if waitErr != nil {
			return stdout.String(), stderr.String(), errMemorySSHCommand
		}
		return stdout.String(), stderr.String(), nil
	}
}

func (s *nativeMemorySSHSession) Close() error {
	if s == nil || s.client == nil {
		return nil
	}
	return s.client.Close()
}

func memorySSHAuthMethods(request memory.SSHDialRequest) ([]ssh.AuthMethod, error) {
	authMethods := make([]ssh.AuthMethod, 0, 2)
	privateKey := strings.TrimSpace(request.PrivateKey)
	if privateKey == "" && strings.Contains(request.Secret, "PRIVATE KEY") {
		privateKey = request.Secret
	}
	if privateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(privateKey))
		if err != nil {
			return nil, errMemorySSHAuth
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}
	password := request.Password
	if password == "" && privateKey == "" {
		password = request.Secret
	}
	if password != "" {
		authMethods = append(authMethods, ssh.Password(password))
	}
	if len(authMethods) == 0 {
		return nil, errMemorySSHAuth
	}
	return authMethods, nil
}

func memorySSHEndpoint(host string, port int) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, "\r\n\t /?#") || strings.Contains(host, "://") {
		return "", errMemorySSHTransport
	}
	if parsedHost, parsedPort, err := net.SplitHostPort(host); err == nil {
		if parsedHost == "" {
			return "", errMemorySSHTransport
		}
		parsedPortNumber, parseErr := strconv.Atoi(parsedPort)
		if parseErr != nil || parsedPortNumber < 1 || parsedPortNumber > 65535 {
			return "", errMemorySSHTransport
		}
		if port != 0 && port != 22 && port != parsedPortNumber {
			return "", errMemorySSHTransport
		}
		host, port = parsedHost, parsedPortNumber
	} else if strings.Contains(host, ":") && net.ParseIP(strings.Trim(host, "[]")) == nil {
		return "", errMemorySSHTransport
	}
	if port == 0 {
		port = 22
	}
	if port < 1 || port > 65535 {
		return "", errMemorySSHTransport
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port)), nil
}

func allowedMemorySSHCommand(command string) bool {
	switch command {
	case memory.LinuxMemoryCommand, memory.LinuxTestCommand:
		return true
	default:
		return false
	}
}

func normalizeMemorySSHFingerprint(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 512 || strings.ContainsAny(value, "\r\n\t") {
		return "", memory.ErrFingerprintRequired
	}
	prefix, body, ok := strings.Cut(value, ":")
	if !ok || !strings.EqualFold(prefix, "sha256") || body == "" {
		return "", errMemorySSHFingerprint
	}
	return "SHA256:" + body, nil
}

func memorySSHFingerprintMatch(expected, presented string) bool {
	expected = strings.TrimSpace(expected)
	presented = strings.TrimSpace(presented)
	if expected == "" || presented == "" {
		return false
	}
	expectedPrefix, expectedBody, expectedOK := strings.Cut(expected, ":")
	presentedPrefix, presentedBody, presentedOK := strings.Cut(presented, ":")
	if !expectedOK || !presentedOK || !strings.EqualFold(expectedPrefix, presentedPrefix) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expectedBody), []byte(presentedBody)) == 1
}

func memorySSHOperationContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	if timeout <= 0 {
		timeout = defaultMemorySSHTimeout
	}
	return context.WithTimeout(ctx, timeout)
}

func memorySSHRemainingTimeout(ctx context.Context) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining > 0 {
			return remaining
		}
		return time.Nanosecond
	}
	return defaultMemorySSHTimeout
}

func memorySSHContextOr(err error, ctx context.Context, fallback error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fallback
}

func memorySSHHandshakeError(err error, expected, presented string, ctx context.Context) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	var mismatch *memory.FingerprintMismatchError
	if errors.As(err, &mismatch) {
		return mismatch
	}
	if presented != "" && !memorySSHFingerprintMatch(expected, presented) {
		return &memory.FingerprintMismatchError{Expected: expected, Presented: presented}
	}
	var authErr *ssh.ServerAuthError
	if errors.As(err, &authErr) {
		return errMemorySSHAuth
	}
	return errMemorySSHTransport
}

func boundedMemorySSHOutput(value int) int {
	if value <= 0 {
		return memory.DefaultMaxOutputBytes
	}
	if value > maxMemorySSHOutput {
		return maxMemorySSHOutput
	}
	return value
}

type boundedMemorySSHBuffer struct {
	bytes.Buffer
	limit    int
	exceeded bool
}

func (b *boundedMemorySSHBuffer) Write(value []byte) (int, error) {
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

// ReadFrom prevents io.Copy from using bytes.Buffer.ReadFrom, which would
// bypass Write and defeat the output bound promoted by the embedded buffer.
func (b *boundedMemorySSHBuffer) ReadFrom(reader io.Reader) (int64, error) {
	var total int64
	buffer := make([]byte, 32*1024)
	for {
		read, err := reader.Read(buffer)
		if read > 0 {
			total += int64(read)
			if !b.exceeded {
				_, _ = b.Write(buffer[:read])
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return total, nil
			}
			return total, err
		}
	}
}

var _ io.Writer = (*boundedMemorySSHBuffer)(nil)
var _ memory.SSHDialer = (*nativeMemorySSHDialer)(nil)
var _ memory.SSHSession = (*nativeMemorySSHSession)(nil)
