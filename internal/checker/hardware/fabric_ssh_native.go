package hardware

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

var (
	errNativeSSHTransport = errors.New("Fabric OS SSH transport failed")
	errNativeSSHOutput    = errors.New("Fabric OS SSH output exceeded the configured limit")
)

// SSHCredential is input-only material for a native Fabric OS read-only
// connection. It must never be copied into a HardwareResult or persisted.
type SSHCredential struct {
	Username   string
	Password   string
	PrivateKey []byte
}

// NativeFabricOSSSHPort is a pure-Go implementation of FabricSSHPort. Each
// operation opens a short-lived SSH connection, verifies the pinned host key
// (or applies the explicit legacy unknown-key policy), executes one reviewed
// command, bounds its output, and closes the connection.
// The credential is retained only in memory for the lifetime of the port.
type NativeFabricOSSSHPort struct {
	target     TargetConfig
	credential SSHCredential
	dial       func(context.Context) (*ssh.Client, string, error)
	threePAR   bool
}

func NewThreePARHealthSSHPort(target TargetConfig, credential SSHCredential) (FabricSSHPort, error) {
	if strings.TrimSpace(target.SSH.ExpectedFingerprint) == "" {
		return nil, ErrFingerprintConfirmation
	}
	u, err := url.Parse(target.Address)
	if err != nil || u.Hostname() == "" {
		return nil, ErrUnsupported
	}
	target.Address = net.JoinHostPort(u.Hostname(), "22")
	target.Platform = PlatformFabricOS
	target.Protocol = ProtocolSSH
	target.SSH.AcceptUnknownHostKeys = false
	if err := validateNativeFabricTarget(target); err != nil {
		return nil, err
	}
	port := &NativeFabricOSSSHPort{target: target, credential: credential, threePAR: true}
	port.dial = port.dialSSH
	return port, nil
}

// NewFabricOSSSHPort constructs the production Fabric OS SSH port. A pinned
// fingerprint is mandatory unless this Target explicitly enables the legacy
// in-memory acceptance policy. First-use confirmation is not a trust decision
// for this native port.
func NewFabricOSSSHPort(target TargetConfig, credential SSHCredential) (FabricSSHPort, error) {
	if err := validateNativeFabricTarget(target); err != nil {
		return nil, err
	}
	port := &NativeFabricOSSSHPort{target: target, credential: credential}
	port.dial = port.dialSSH
	return port, nil
}

// NewNativeFabricOSSSHPort is an explicit alias for callers that want to make
// the transport implementation visible at the call site.
func NewNativeFabricOSSSHPort(target TargetConfig, credential SSHCredential) (FabricSSHPort, error) {
	return NewFabricOSSSHPort(target, credential)
}

// NewNativeFabricOSSSHAdapter wires the native port into the existing
// FabricAdapter without exposing a generic shell or transport client.
func NewNativeFabricOSSSHAdapter(target TargetConfig, credential SSHCredential) (*FabricAdapter, error) {
	port, err := NewFabricOSSSHPort(target, credential)
	if err != nil {
		return nil, err
	}
	return NewFabricAdapter(target, nil, port), nil
}

func validateNativeFabricTarget(target TargetConfig) error {
	if target.Platform != "" && target.Platform != PlatformFabricOS {
		return ErrUnsupported
	}
	if target.Protocol != "" && target.Protocol != ProtocolSSH {
		return ErrUnsupported
	}
	if strings.TrimSpace(target.SSH.ExpectedFingerprint) == "" && !target.SSH.AcceptUnknownHostKeys {
		return ErrFingerprintConfirmation
	}
	if _, err := fabricSSHAddress(target.Address); err != nil {
		return ErrUnsupported
	}
	if strings.TrimSpace(target.ID) == "" || strings.TrimSpace(target.Name) == "" {
		return ErrUnsupported
	}
	if strings.TrimSpace(target.Address) == "" {
		return ErrUnsupported
	}
	return nil
}

func (p *NativeFabricOSSSHPort) Fingerprint(ctx context.Context) (string, error) {
	if p == nil || p.dial == nil {
		return "", errNativeSSHTransport
	}
	operation, cancel := p.operationContext(ctx)
	defer cancel()
	client, fingerprint, err := p.dial(operation)
	if client != nil {
		_ = client.Close()
	}
	if err != nil {
		return "", err
	}
	return fingerprint, nil
}

func (p *NativeFabricOSSSHPort) RunFabricCommand(ctx context.Context, command FabricSSHCommand) (string, error) {
	if p != nil && ((p.threePAR && command != CommandThreePARHealth) || (!p.threePAR && command == CommandThreePARHealth)) {
		return "", ErrUnsupported
	}
	if err := validateFabricCommand(command); err != nil {
		return "", ErrUnsupported
	}
	if p == nil || p.dial == nil {
		return "", errNativeSSHTransport
	}
	operation, cancel := p.operationContext(ctx)
	defer cancel()
	client, _, err := p.dial(operation)
	if err != nil {
		return "", err
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return "", errNativeSSHTransport
	}
	defer session.Close()

	output := &boundedSSHOutput{limit: p.target.limits().MaxResponseSize}
	session.Stdout = output
	session.Stderr = io.Discard
	if err := session.Start(command.CommandText()); err != nil {
		return "", errNativeSSHTransport
	}
	wait := make(chan error, 1)
	go func() { wait <- session.Wait() }()
	select {
	case <-operation.Done():
		_ = client.Close()
		if errors.Is(operation.Err(), context.Canceled) && ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrTimeout
	case waitErr := <-wait:
		if output.overflow {
			return "", ErrResponseLimit
		}
		if waitErr != nil {
			return "", errNativeSSHTransport
		}
		return output.String(), nil
	}
}

func (p *NativeFabricOSSSHPort) operationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, p.target.limits().Timeout)
}

func (p *NativeFabricOSSSHPort) dialSSH(ctx context.Context) (*ssh.Client, string, error) {
	address, err := fabricSSHAddress(p.target.Address)
	if err != nil {
		return nil, "", ErrUnsupported
	}
	if strings.TrimSpace(p.target.SSH.ExpectedFingerprint) == "" && !p.target.SSH.AcceptUnknownHostKeys {
		return nil, "", ErrFingerprintConfirmation
	}

	authMethods := make([]ssh.AuthMethod, 0, 2)
	if len(p.credential.PrivateKey) > 0 {
		signer, parseErr := ssh.ParsePrivateKey(p.credential.PrivateKey)
		if parseErr != nil {
			return nil, "", ErrAuthentication
		}
		authMethods = append(authMethods, ssh.PublicKeys(signer))
	}
	if p.credential.Password != "" {
		authMethods = append(authMethods, ssh.Password(p.credential.Password))
	}
	if strings.TrimSpace(p.credential.Username) == "" || len(authMethods) == 0 {
		return nil, "", ErrAuthentication
	}

	var fingerprint string
	config := &ssh.ClientConfig{
		User:            p.credential.Username,
		Auth:            authMethods,
		HostKeyCallback: pinnedFabricHostKeyCallback(p.target.SSH.ExpectedFingerprint, p.target.SSH.AcceptUnknownHostKeys, &fingerprint),
		Timeout:         p.target.limits().Timeout,
	}
	if p.threePAR {
		config.Config.KeyExchanges = append(ssh.SupportedAlgorithms().KeyExchanges, ssh.KeyExchangeDHGEXSHA256)
		config.HostKeyAlgorithms = append(ssh.SupportedAlgorithms().HostKeys, ssh.KeyAlgoRSA)
		config.HostKeyCallback = func(_ string, _ net.Addr, key ssh.PublicKey) error {
			fingerprint = ssh.FingerprintSHA256(key)
			if fingerprint != strings.TrimSpace(p.target.SSH.ExpectedFingerprint) {
				return ErrFingerprintMismatch
			}
			return nil
		}
	}
	dialer := &net.Dialer{Timeout: p.target.limits().Timeout}
	connection, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, "", ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, "", ErrTimeout
		}
		return nil, "", errNativeSSHTransport
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}
	clientConnection, channels, requests, err := ssh.NewClientConn(connection, address, config)
	if err != nil {
		_ = connection.Close()
		return nil, "", nativeSSHHandshakeError(err)
	}
	_ = connection.SetDeadline(time.Time{})
	return ssh.NewClient(clientConnection, channels, requests), fingerprint, nil
}

func pinnedFabricHostKeyCallback(expected string, acceptUnknown bool, actual *string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fingerprint := ssh.FingerprintSHA256(key)
		if actual != nil {
			*actual = fingerprint
		}
		if strings.TrimSpace(expected) == "" && acceptUnknown {
			return nil
		}
		if _, err := VerifyFingerprint(expected, fingerprint, false); err != nil {
			return err
		}
		return nil
	}
}

func nativeSSHHandshakeError(err error) error {
	if errors.Is(err, ErrFingerprintConfirmation) {
		return ErrFingerprintConfirmation
	}
	if errors.Is(err, ErrFingerprintMismatch) {
		return ErrFingerprintMismatch
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrTimeout
	}
	var authErr *ssh.ServerAuthError
	if errors.As(err, &authErr) {
		return ErrAuthentication
	}
	return errNativeSSHTransport
}

func fabricSSHAddress(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" || strings.Contains(value, "://") || strings.ContainsAny(value, "/?#") {
		return "", ErrUnsupported
	}
	if host, port, err := net.SplitHostPort(value); err == nil {
		if host == "" {
			return "", ErrUnsupported
		}
		parsedPort, parseErr := strconv.Atoi(port)
		if parseErr != nil || parsedPort < 1 || parsedPort > 65535 {
			return "", ErrUnsupported
		}
		return net.JoinHostPort(host, strconv.Itoa(parsedPort)), nil
	}
	if net.ParseIP(value) == nil && strings.Contains(value, ":") {
		return "", ErrUnsupported
	}
	return net.JoinHostPort(value, "22"), nil
}

type boundedSSHOutput struct {
	bytes.Buffer
	limit    int
	overflow bool
}

func (b *boundedSSHOutput) Write(data []byte) (int, error) {
	if b.limit <= 0 {
		b.overflow = true
		return 0, errNativeSSHOutput
	}
	remaining := b.limit - b.Len()
	if remaining <= 0 {
		b.overflow = true
		return 0, errNativeSSHOutput
	}
	if len(data) > remaining {
		_, _ = b.Buffer.Write(data[:remaining])
		b.overflow = true
		return remaining, errNativeSSHOutput
	}
	return b.Buffer.Write(data)
}
