package hardware

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var (
	ErrInsecureHTTPNotAllowed   = errors.New("insecure HTTP is not allowed for this target")
	ErrInsecureTLSNotAllowed    = errors.New("insecure TLS is not allowed for this target")
	ErrInsecureTransportWarning = errors.New("an insecure transport exception requires a visible warning")
	ErrFingerprintConfirmation  = errors.New("SSH host fingerprint requires first-use confirmation")
	ErrFingerprintMismatch      = errors.New("SSH host fingerprint does not match the pinned fingerprint")
	ErrMissingCustomCA          = errors.New("custom CA policy contains no certificate")
)

func (p HTTPPolicy) ValidateURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("invalid management URL")
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		if p.AllowInsecureTLS && strings.TrimSpace(p.Warning) == "" {
			return ErrInsecureTransportWarning
		}
	case "http":
		if !p.AllowInsecureHTTP {
			return ErrInsecureHTTPNotAllowed
		}
		if strings.TrimSpace(p.Warning) == "" {
			return ErrInsecureTransportWarning
		}
	default:
		return fmt.Errorf("unsupported management URL scheme %q", u.Scheme)
	}
	ca := strings.TrimSpace(p.CustomCAPEM)
	if ca != "" && !strings.Contains(strings.ToLower(ca), "begin certificate") {
		return ErrMissingCustomCA
	}
	return nil
}

func (p HTTPPolicy) Insecure() bool {
	return p.AllowInsecureHTTP || p.AllowInsecureTLS
}

func (p HTTPPolicy) ValidateEndpoint(raw string) error {
	if err := p.ValidateURL(raw); err != nil {
		return err
	}
	u, _ := url.Parse(raw)
	if strings.EqualFold(u.Scheme, "http") && !p.AllowInsecureHTTP {
		return ErrInsecureHTTPNotAllowed
	}
	return nil
}

// FingerprintDecision makes the TOFU rule explicit for callers that persist
// fingerprints outside the checker. The checker never silently accepts a new
// key and never persists a fingerprint itself.
type FingerprintDecision string

const (
	FingerprintPinned       FingerprintDecision = "pinned"
	FingerprintNeedsConfirm FingerprintDecision = "needs-confirmation"
)

func VerifyFingerprint(expected, actual string, firstUseConfirmed bool) (FingerprintDecision, error) {
	expected = normalizeFingerprint(expected)
	actual = normalizeFingerprint(actual)
	if actual == "" {
		return "", fmt.Errorf("empty SSH fingerprint")
	}
	if expected == "" {
		if !firstUseConfirmed {
			return FingerprintNeedsConfirm, ErrFingerprintConfirmation
		}
		return FingerprintNeedsConfirm, nil
	}
	if subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) != 1 {
		return "", ErrFingerprintMismatch
	}
	return FingerprintPinned, nil
}

func normalizeFingerprint(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	value = strings.TrimPrefix(value, "sha256:")
	value = strings.ReplaceAll(value, ":", "")
	value = strings.ReplaceAll(value, " ", "")
	return value
}

func FingerprintSHA256(publicKey []byte) string {
	digest := sha256.Sum256(publicKey)
	return "sha256:" + hex.EncodeToString(digest[:])
}

type FingerprintStore interface {
	LoadFingerprint(context.Context, string) (string, error)
	SaveFingerprint(context.Context, string, string) error
}

// ValidateFingerprintStore is intentionally small and local to this package;
// adapters never receive a generic credential or persistence client.
func ValidateFingerprintStore(ctx context.Context, store FingerprintStore, targetID, actual string, firstUseConfirmed bool) error {
	if store == nil {
		_, err := VerifyFingerprint("", actual, firstUseConfirmed)
		return err
	}
	expected, err := store.LoadFingerprint(ctx, targetID)
	if err != nil {
		return fmt.Errorf("load SSH fingerprint: %w", err)
	}
	decision, err := VerifyFingerprint(expected, actual, firstUseConfirmed)
	if err != nil {
		return err
	}
	if decision == FingerprintNeedsConfirm && expected == "" {
		if err := store.SaveFingerprint(ctx, targetID, normalizeFingerprint(actual)); err != nil {
			return fmt.Errorf("save SSH fingerprint: %w", err)
		}
	}
	return nil
}
