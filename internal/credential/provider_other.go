//go:build !windows

package credential

// NewDefaultProvider keeps non-Windows development and CI deterministic. The
// Windows build selects the Credential Manager implementation in
// provider_windows.go.
func NewDefaultProvider() Provider { return NewMemoryProvider() }
