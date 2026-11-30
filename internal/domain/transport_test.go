package domain

import (
	"errors"
	"testing"
)

func TestNormalizeSSHFingerprintCanonicalizesOpenSSHPadding(t *testing.T) {
	canonical, err := NormalizeSSHFingerprint(" sha256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA= ")
	if err != nil {
		t.Fatal(err)
	}
	if canonical != "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" {
		t.Fatalf("canonical fingerprint = %q", canonical)
	}
	if !SSHFingerprintsEqual(canonical, "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=") {
		t.Fatal("equivalent padded and unpadded fingerprints did not compare equal")
	}
}

func TestNormalizeSSHFingerprintRejectsArbitraryText(t *testing.T) {
	for _, value := range []string{"", "sha256:not-a-digest", "md5:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "SHA256:AAAAAAAA"} {
		if _, err := NormalizeSSHFingerprint(value); !errors.Is(err, ErrInvalidSSHFingerprint) {
			t.Errorf("NormalizeSSHFingerprint(%q) = %v, want ErrInvalidSSHFingerprint", value, err)
		}
	}
}
