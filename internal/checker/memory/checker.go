package memory

import (
	"context"
	"errors"
	"strings"
	"time"
)

type CheckerMetadata struct {
	Key         string `json:"key"`
	DisplayName string `json:"display_name"`
	Version     string `json:"version"`
}

// Checker composes the two platform collectors without exposing a generic
// shell, PowerShell, or SSH interface to callers.
type Checker struct {
	Windows WindowsCollector
	Linux   LinuxCollector
}

func NewChecker(windows WindowsCollector, linux LinuxCollector) *Checker {
	return &Checker{Windows: windows, Linux: linux}
}

func (c *Checker) Metadata() CheckerMetadata {
	return CheckerMetadata{Key: CheckerKey, DisplayName: "Server Memory", Version: CheckerVersion}
}

func (c *Checker) Key() string { return CheckerKey }

func (c *Checker) Validate(target Target) []ValidationError {
	return target.Validate()
}

func (c *Checker) TestConnection(ctx context.Context, request RunRequest) ConnectionResult {
	if validation := request.Target.Validate(); len(validation) > 0 {
		return connectionUnknown("Target configuration is invalid", ErrorCodeInvalidConfiguration, time.Now().UTC(), map[string]any{"validation": validationMessage(validation)})
	}
	switch strings.ToLower(strings.TrimSpace(request.Target.OS)) {
	case "windows":
		return c.Windows.TestConnection(ctx, request)
	case "linux":
		return c.Linux.TestConnection(ctx, request)
	default:
		return connectionUnknown("Unsupported Server Memory platform", ErrorCodeUnsupportedPlatform, time.Now().UTC(), nil)
	}
}

func (c *Checker) Run(ctx context.Context, request RunRequest) Result {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		code := ErrorCodeCancelled
		if errors.Is(err, context.DeadlineExceeded) {
			code = ErrorCodeTimeout
		}
		result := unknownResultWithContext(ctx, request.Target, err, code, request.Credential.SecretValue())
		result.RunID = request.RunID
		return result
	}
	switch strings.ToLower(strings.TrimSpace(request.Target.OS)) {
	case "windows":
		return c.Windows.Run(ctx, request)
	case "linux":
		return c.Linux.Run(ctx, request)
	default:
		result := unknownResult(request.Target, errors.New("unsupported Server Memory platform"), ErrorCodeUnsupportedPlatform)
		result.RunID = request.RunID
		return result
	}
}

func RunTarget(ctx context.Context, request RunRequest) Result {
	return NewChecker(NewWindowsCollector(nil), NewLinuxCollector(nil, nil, nil)).Run(ctx, request)
}

func TestConnection(ctx context.Context, request RunRequest) ConnectionResult {
	return NewChecker(NewWindowsCollector(nil), NewLinuxCollector(nil, nil, nil)).TestConnection(ctx, request)
}
