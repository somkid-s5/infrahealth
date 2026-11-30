package memory

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

type LinuxCommand string

const (
	LinuxCommandMemory LinuxCommand = "memory"
	LinuxCommandTest   LinuxCommand = "test"
)

const (
	LinuxMemoryCommand = "free -b"
	LinuxTestCommand   = "uname -s"
)

// The slice is intentionally explicit and ordered. A caller can select a
// named operation but cannot supply a shell command.
func AllowedLinuxCommands() []LinuxCommand {
	return []LinuxCommand{LinuxCommandMemory, LinuxCommandTest}
}

func FixedLinuxCommand(command LinuxCommand) (string, bool) {
	switch command {
	case LinuxCommandMemory:
		return LinuxMemoryCommand, true
	case LinuxCommandTest:
		return LinuxTestCommand, true
	default:
		return "", false
	}
}

type MemoryFingerprintStore struct {
	mu           sync.RWMutex
	fingerprints map[string]string
}

func NewMemoryFingerprintStore() *MemoryFingerprintStore {
	return &MemoryFingerprintStore{fingerprints: make(map[string]string)}
}

func (s *MemoryFingerprintStore) Get(_ context.Context, targetID string) (string, bool, error) {
	if s == nil {
		return "", false, errors.New("SSH fingerprint store is not configured")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	fingerprint, ok := s.fingerprints[targetID]
	return fingerprint, ok, nil
}

func (s *MemoryFingerprintStore) Put(_ context.Context, targetID, fingerprint string) error {
	if s == nil {
		return errors.New("SSH fingerprint store is not configured")
	}
	fingerprint, err := normalizeFingerprint(fingerprint)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fingerprints == nil {
		s.fingerprints = make(map[string]string)
	}
	s.fingerprints[targetID] = fingerprint
	return nil
}

func normalizeFingerprint(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, "\r\n\t") || len(value) > 512 {
		return "", errors.New("SSH fingerprint is invalid")
	}
	if index := strings.IndexByte(value, ':'); index > 0 {
		return strings.ToUpper(value[:index]) + value[index:], nil
	}
	return value, nil
}

func fingerprintsMatch(expected, presented string) bool {
	expected, expectedErr := normalizeFingerprint(expected)
	presented, presentedErr := normalizeFingerprint(presented)
	if expectedErr != nil || presentedErr != nil {
		return false
	}
	if expectedPrefix, expectedBody, ok := strings.Cut(expected, ":"); ok {
		presentedPrefix, presentedBody, presentedOK := strings.Cut(presented, ":")
		return presentedOK && strings.EqualFold(expectedPrefix, presentedPrefix) && expectedBody == presentedBody
	}
	return expected == presented
}

func VerifyFingerprint(ctx context.Context, target Target, presented string, store FingerprintStore, confirmer FingerprintConfirmer) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	presented, err := normalizeFingerprint(presented)
	if err != nil {
		return err
	}
	if store == nil {
		return errors.New("SSH fingerprint store is not configured")
	}
	expected, found, err := store.Get(ctx, target.ID)
	if err != nil {
		return fmt.Errorf("load SSH fingerprint: %w", err)
	}
	if found {
		if !fingerprintsMatch(expected, presented) {
			return &FingerprintMismatchError{Expected: expected, Presented: presented}
		}
		return nil
	}
	if confirmer == nil {
		return ErrFingerprintRequired
	}
	confirmed, err := confirmer.Confirm(ctx, target, presented)
	if err != nil {
		return fmt.Errorf("confirm SSH fingerprint: %w", err)
	}
	if !confirmed {
		return ErrFingerprintRequired
	}
	if err := store.Put(ctx, target.ID, presented); err != nil {
		return fmt.Errorf("save SSH fingerprint: %w", err)
	}
	return nil
}

type LinuxCollector struct {
	Dialer         SSHDialer
	Fingerprints   FingerprintStore
	Confirmer      FingerprintConfirmer
	MaxOutputBytes int
	Clock          func() time.Time
}

func NewLinuxCollector(dialer SSHDialer, fingerprints FingerprintStore, confirmer FingerprintConfirmer) LinuxCollector {
	return LinuxCollector{Dialer: dialer, Fingerprints: fingerprints, Confirmer: confirmer, MaxOutputBytes: DefaultMaxOutputBytes, Clock: time.Now}
}

func (c LinuxCollector) now() time.Time {
	if c.Clock == nil {
		return time.Now()
	}
	return c.Clock()
}

func (c LinuxCollector) limit() int {
	if c.MaxOutputBytes <= 0 {
		return DefaultMaxOutputBytes
	}
	if c.MaxOutputBytes > 4*1024*1024 {
		return 4 * 1024 * 1024
	}
	return c.MaxOutputBytes
}

func (c LinuxCollector) Run(ctx context.Context, request RunRequest) Result {
	started := c.now().UTC()
	if ctx == nil {
		ctx = context.Background()
	}
	if validation := request.Target.Validate(); len(validation) > 0 {
		return invalidTargetResult(request.Target, validationMessage(validation))
	}
	operation, cancel := context.WithTimeout(ctx, request.EffectiveTimeout())
	defer cancel()
	if c.Dialer == nil {
		result := unknownResult(request.Target, errors.New("SSH adapter is not configured"), ErrorCodeCollection)
		result.RunID, result.StartedAt = request.RunID, started
		return finishWithClock(result, started, c.now)
	}
	session, err := c.Dialer.Dial(operation, SSHDialRequest{
		Host:                request.Target.Host,
		Port:                request.Target.EffectivePort(),
		Username:            request.Credential.Username,
		Password:            request.Credential.Password,
		PrivateKey:          request.Credential.PrivateKey,
		Secret:              request.Credential.SecretValue(),
		CredentialRef:       request.Target.CredentialRef,
		ExpectedFingerprint: request.Target.SSHFingerprint,
		Timeout:             request.EffectiveTimeout(),
	})
	if err != nil {
		return c.failure(request, started, operation, err, ErrorCodeCollection)
	}
	if session == nil {
		return c.failure(request, started, operation, errors.New("SSH adapter returned no session"), ErrorCodeCollection)
	}
	defer session.Close()
	if err := VerifyFingerprint(operation, request.Target, session.Fingerprint(), c.Fingerprints, c.Confirmer); err != nil {
		code := errorCodeFor(err, operation, ErrorCodeCollection)
		return c.failure(request, started, operation, err, code)
	}
	command, ok := FixedLinuxCommand(LinuxCommandMemory)
	if !ok {
		return c.failure(request, started, operation, errors.New("Linux memory command is not allowlisted"), ErrorCodeCollection)
	}
	stdout, stderr, runErr := session.Run(operation, command, c.limit())
	stdout, stdoutTruncated := BoundedOutput(stdout, c.limit())
	stderr, stderrTruncated := BoundedOutput(stderr, c.limit())
	if stdoutTruncated || stderrTruncated {
		return c.failure(request, started, operation, ErrOutputLimit, ErrorCodeOutputLimit)
	}
	if runErr != nil {
		return c.failure(request, started, operation, firstError(runErr, errors.New("Linux memory command failed")), ErrorCodeCollection)
	}
	if strings.TrimSpace(stderr) != "" && strings.TrimSpace(stdout) == "" {
		return c.failure(request, started, operation, errors.New("Linux memory command returned no output"), ErrorCodeCollection)
	}
	parsed, parseErr := ParseLinuxMemoryOutput(stdout, request.Target)
	if parseErr != nil {
		return c.failure(request, started, operation, parseErr, ErrorCodeCollection)
	}
	parsed.RunID = request.RunID
	parsed.StartedAt = started
	parsed.CompletedAt = c.now().UTC()
	parsed.DurationMS = nonNegativeMillis(parsed.CompletedAt.Sub(started))
	parsed.CollectionMethod = "SSH fixed read-only command (free -b)"
	parsed.Evidence["ssh_fingerprint"] = session.Fingerprint()
	return sanitizeResultWithSecrets(parsed, request.Credential.SecretValue())
}

func (c LinuxCollector) failure(request RunRequest, started time.Time, ctx context.Context, err error, fallback ErrorCode) Result {
	code := errorCodeFor(err, ctx, fallback)
	result := unknownResultWithContext(ctx, request.Target, err, code, request.Credential.SecretValue())
	result.RunID, result.StartedAt = request.RunID, started
	return finishWithClock(result, started, c.now)
}

func (c LinuxCollector) TestConnection(ctx context.Context, request RunRequest) ConnectionResult {
	started := c.now().UTC()
	if ctx == nil {
		ctx = context.Background()
	}
	if validation := request.Target.Validate(); len(validation) > 0 {
		return connectionUnknown("Target configuration is invalid", ErrorCodeInvalidConfiguration, started, map[string]any{"validation": validationMessage(validation)})
	}
	if c.Dialer == nil {
		return connectionUnknown("SSH capability is unavailable", ErrorCodeCollection, started, nil)
	}
	operation, cancel := context.WithTimeout(ctx, request.EffectiveTimeout())
	defer cancel()
	session, err := c.Dialer.Dial(operation, SSHDialRequest{
		Host:                request.Target.Host,
		Port:                request.Target.EffectivePort(),
		Username:            request.Credential.Username,
		Password:            request.Credential.Password,
		PrivateKey:          request.Credential.PrivateKey,
		Secret:              request.Credential.SecretValue(),
		CredentialRef:       request.Target.CredentialRef,
		ExpectedFingerprint: request.Target.SSHFingerprint,
		Timeout:             request.EffectiveTimeout(),
	})
	if err != nil {
		code := errorCodeFor(err, operation, ErrorCodeCollection)
		return connectionUnknown(unknownSummary(code), code, started, nil)
	}
	if session == nil {
		return connectionUnknown("SSH capability is unavailable", ErrorCodeCollection, started, nil)
	}
	defer session.Close()
	if err := VerifyFingerprint(operation, request.Target, session.Fingerprint(), c.Fingerprints, c.Confirmer); err != nil {
		code := errorCodeFor(err, operation, ErrorCodeCollection)
		return connectionUnknown(unknownSummary(code), code, started, nil)
	}
	command, ok := FixedLinuxCommand(LinuxCommandTest)
	if !ok {
		return connectionUnknown("SSH test command is not allowlisted", ErrorCodeCollection, started, nil)
	}
	stdout, stderr, runErr := session.Run(operation, command, c.limit())
	if _, truncated := BoundedOutput(stdout, c.limit()); truncated {
		return connectionUnknown(unknownSummary(ErrorCodeOutputLimit), ErrorCodeOutputLimit, started, nil)
	}
	if _, truncated := BoundedOutput(stderr, c.limit()); truncated {
		return connectionUnknown(unknownSummary(ErrorCodeOutputLimit), ErrorCodeOutputLimit, started, nil)
	}
	if runErr != nil || (strings.TrimSpace(stdout) == "" && strings.TrimSpace(stderr) != "") {
		code := errorCodeFor(firstError(runErr, errors.New("SSH capability check failed")), operation, ErrorCodeCollection)
		return connectionUnknown(unknownSummary(code), code, started, nil)
	}
	return connectionOK("SSH authentication and read-only capability check succeeded", "SSH fixed read-only command", started, map[string]any{"ssh_fingerprint": session.Fingerprint()})
}

func ParseLinuxMemoryOutput(output string, target Target) (Result, error) {
	output, truncated := BoundedOutput(output, DefaultMaxOutputBytes)
	if truncated {
		return Result{}, ErrOutputLimit
	}
	var fields []string
	for _, line := range strings.Split(output, "\n") {
		candidate := strings.Fields(line)
		if len(candidate) > 0 && strings.TrimSuffix(candidate[0], ":") == "Mem" {
			fields = candidate
			break
		}
	}
	if len(fields) < 4 {
		return Result{}, errors.New("Linux output did not contain a complete Mem row")
	}
	parse := func(index int) (int64, error) {
		if index >= len(fields) {
			return 0, errors.New("Linux output did not contain a complete memory row")
		}
		value, err := strconv.ParseInt(fields[index], 10, 64)
		if err != nil || value < 0 {
			return 0, fmt.Errorf("Linux memory field %q is invalid", fields[index])
		}
		return value, nil
	}
	total, err := parse(1)
	if err != nil || total <= 0 {
		return Result{}, errors.New("Linux host returned invalid total memory")
	}
	used, err := parse(2)
	if err != nil {
		return Result{}, err
	}
	free, err := parse(3)
	if err != nil {
		return Result{}, err
	}
	available := free
	if len(fields) >= 7 {
		available, err = parse(6)
		if err != nil {
			return Result{}, err
		}
	}
	measurements, err := measurementsFromBytes(total, used, available, free)
	if err != nil {
		return Result{}, err
	}
	return resultFromMemory(RunRequest{Target: target}, time.Now().UTC(), measurements, map[string]any{
		"command": LinuxMemoryCommand,
		"source":  "procps free",
	}, "SSH fixed read-only command (free -b)"), nil
}
