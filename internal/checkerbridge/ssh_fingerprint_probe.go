package checkerbridge

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/infrahealth/desktop/internal/domain"
	"golang.org/x/crypto/ssh"
)

const (
	defaultSSHFingerprintProbeTimeout = 30 * time.Second
	maxSSHFingerprintProbeTimeout     = 5 * time.Minute
)

var errSSHFingerprintProbe = errors.New("SSH host fingerprint could not be observed")

// SSHFingerprintProbe performs only the SSH transport handshake needed to
// observe a host key. It deliberately has no credential or channel surface:
// the connection is closed immediately after the key exchange and before any
// remote command or authenticated session is opened.
type SSHFingerprintProbe struct {
	Timeout time.Duration
}

func NewSSHFingerprintProbe() *SSHFingerprintProbe { return &SSHFingerprintProbe{} }

func (p *SSHFingerprintProbe) Probe(ctx context.Context, target domain.Target) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	endpoint, err := sshFingerprintEndpoint(target)
	if err != nil {
		return "", err
	}
	timeout := p.timeout(target)
	operation, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	connection, err := (&net.Dialer{}).DialContext(operation, "tcp", endpoint)
	if err != nil {
		return "", sshFingerprintProbeError(operation)
	}
	if deadline, ok := operation.Deadline(); ok {
		_ = connection.SetDeadline(deadline)
	}

	var presented string
	config := &ssh.ClientConfig{
		// The probe intentionally uses the SSH "none" authentication attempt
		// built into x/crypto/ssh. No Credential Profile material is sent.
		User: "infrahealth-fingerprint-probe",
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			presented = ssh.FingerprintSHA256(key)
			return nil
		},
		Timeout: remainingSSHFingerprintProbeTimeout(operation),
	}
	platform := strings.ToLower(strings.TrimSpace(target.Configuration["platform"]))
	if target.CheckerKey == domain.CheckerHardware && (platform == "hpe-primera" || platform == "hpe-3par") {
		config.Config.KeyExchanges = append(ssh.SupportedAlgorithms().KeyExchanges, ssh.KeyExchangeDHGEXSHA256)
		config.HostKeyAlgorithms = append(ssh.SupportedAlgorithms().HostKeys, ssh.KeyAlgoRSA)
	}
	clientConnection, channels, requests, handshakeErr := ssh.NewClientConn(connection, endpoint, config)
	if handshakeErr == nil {
		_ = ssh.NewClient(clientConnection, channels, requests).Close()
	} else {
		// NewClientConn closes failed connections, but closing the original
		// handle as well keeps the probe bounded for unusual implementations.
		_ = connection.Close()
	}
	if presented == "" {
		return "", sshFingerprintProbeError(operation)
	}
	canonical, err := domain.NormalizeSSHFingerprint(presented)
	if err != nil {
		return "", errSSHFingerprintProbe
	}
	return canonical, nil
}

func (p *SSHFingerprintProbe) timeout(target domain.Target) time.Duration {
	timeout := time.Duration(0)
	if p != nil {
		timeout = p.Timeout
	}
	if seconds, err := strconv.Atoi(strings.TrimSpace(target.Configuration["timeoutSeconds"])); err == nil && seconds > 0 {
		timeout = time.Duration(seconds) * time.Second
	}
	if timeout <= 0 {
		timeout = defaultSSHFingerprintProbeTimeout
	}
	if timeout > maxSSHFingerprintProbeTimeout {
		return maxSSHFingerprintProbeTimeout
	}
	return timeout
}

func remainingSSHFingerprintProbeTimeout(ctx context.Context) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining > 0 {
			return remaining
		}
		return time.Nanosecond
	}
	return defaultSSHFingerprintProbeTimeout
}

func sshFingerprintProbeError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return context.Canceled
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return errSSHFingerprintProbe
}

func sshFingerprintEndpoint(target domain.Target) (string, error) {
	configuration := target.Configuration
	switch target.CheckerKey {
	case domain.CheckerMemory:
		osName := strings.ToLower(strings.TrimSpace(configuration["os"]))
		if osName == "" {
			osName = strings.ToLower(strings.TrimSpace(configuration["platform"]))
		}
		if osName != "linux" {
			return "", errors.New("SSH fingerprint observation is supported only for Linux Memory Targets")
		}
		return normalizeSSHFingerprintEndpoint(target.Endpoint, configuredSSHPort(configuration["port"], 22))
	case domain.CheckerOracle:
		paths := splitConfigurationList(configurationValue(configuration, "filesystemPaths", "filesystems", "paths"))
		sshHost := strings.TrimSpace(configurationValue(configuration, "sshHost", "sshAddress"))
		if sshHost == "" && len(paths) == 0 {
			return "", errors.New("Oracle filesystem SSH is not configured for this Target")
		}
		if sshHost == "" {
			sshHost, _ = splitEndpoint(target.Endpoint)
		}
		return normalizeSSHFingerprintEndpoint(sshHost, configuredSSHPort(configuration["sshPort"], 22))
	case domain.CheckerServiceChecks:
		component := strings.ToLower(strings.TrimSpace(configurationValue(configuration, "component")))
		var address string
		switch component {
		case "host", "host-resource", "host-capacity", "zfs":
			address = configurationValue(configuration, "address", "host")
		case "inbound", "inbound-file", "sftp", "file":
			address = configurationValue(configuration, "host", "sftpHost")
		default:
			return "", errors.New("SSH fingerprint observation is supported only for SERVICE-CHECKS host or inbound Targets")
		}
		if strings.TrimSpace(address) == "" {
			address = target.Endpoint
		}
		return normalizeSSHFingerprintEndpoint(address, 22)
	case domain.CheckerHardware:
		platform := strings.ToLower(strings.TrimSpace(configurationValue(configuration, "platform")))
		protocol := strings.ToLower(strings.TrimSpace(configurationValue(configuration, "protocol")))
		if platform == "hpe-primera" || platform == "hpe-3par" {
			u, err := url.Parse(target.Endpoint)
			if err != nil || u.Hostname() == "" {
				return "", errors.New("SSH endpoint is invalid")
			}
			return normalizeSSHFingerprintEndpoint(u.Hostname(), 22)
		}
		if platform != "fabric-os" && platform != "fabric" {
			return "", errors.New("SSH fingerprint observation is supported only for Fabric OS Targets")
		}
		if protocol != "ssh" {
			return "", errors.New("Fabric OS SSH protocol is required for fingerprint observation")
		}
		return normalizeSSHFingerprintEndpoint(target.Endpoint, 22)
	default:
		return "", errors.New("SSH fingerprint observation is unavailable for this Health Checker")
	}
}

func configuredSSHPort(value string, fallback int) int {
	port, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || port < 1 || port > 65535 {
		return fallback
	}
	return port
}

func normalizeSSHFingerprintEndpoint(raw string, defaultPort int) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\r\n\t ") || strings.Contains(raw, "://") || strings.ContainsAny(raw, "/?#") {
		return "", errors.New("SSH endpoint is invalid")
	}
	if host, port, err := net.SplitHostPort(raw); err == nil {
		if strings.TrimSpace(host) == "" {
			return "", errors.New("SSH endpoint is invalid")
		}
		return net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(configuredSSHPort(port, 0))), validSSHFingerprintPort(port)
	}
	if strings.Count(raw, ":") > 0 && net.ParseIP(strings.Trim(raw, "[]")) == nil {
		return "", errors.New("SSH endpoint is invalid")
	}
	host := strings.Trim(raw, "[]")
	if host == "" || defaultPort < 1 || defaultPort > 65535 {
		return "", errors.New("SSH endpoint is invalid")
	}
	return net.JoinHostPort(host, strconv.Itoa(defaultPort)), nil
}

func validSSHFingerprintPort(value string) error {
	port, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || port < 1 || port > 65535 {
		return errors.New("SSH endpoint is invalid")
	}
	return nil
}

var _ interface {
	Probe(context.Context, domain.Target) (string, error)
} = (*SSHFingerprintProbe)(nil)
