package oracle

import (
	"strings"
	"testing"
	"time"
)

func TestTargetValidationCoversDatabaseAndPinnedSSHConfiguration(t *testing.T) {
	target := Target{
		ID:                  "ora-prod-01",
		Name:                "Production Oracle",
		Host:                "db.example.internal",
		Port:                1521,
		ServiceName:         "ORCLPDB1",
		CredentialProfileID: "db-credential",
		Timeout:             30 * time.Second,
		Thresholds:          DefaultThresholds(),
		SSH:                 &SSHConfig{Host: "db.example.internal", Port: 22, CredentialProfileID: "ssh-credential", PinnedFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="},
		Filesystem:          []FilesystemConfig{{Path: "/u01", CapacityGB: 512}},
	}

	if errors := ValidateTarget(target); len(errors) != 0 {
		t.Fatalf("valid target rejected: %+v", errors)
	}

	invalid := target
	invalid.Port = 0
	invalid.ServiceName = ""
	invalid.SID = ""
	invalid.CredentialProfileID = ""
	invalid.Timeout = 0
	invalid.SSH = &SSHConfig{Host: "db.example.internal", Port: 22, CredentialProfileID: "", PinnedFingerprint: "changed-key"}
	invalid.Thresholds.TablespaceWarningPercent = 95
	invalid.Thresholds.TablespaceCriticalPercent = 90
	invalid.Filesystem = []FilesystemConfig{{Path: "relative/path", CapacityGB: -1}}

	validation := ValidateTarget(invalid)
	if len(validation) < 7 {
		t.Fatalf("expected detailed validation errors, got %+v", validation)
	}
	for _, item := range validation {
		if strings.Contains(strings.ToLower(item.Message), "credential") && strings.Contains(item.Message, "password") {
			t.Fatal("validation message exposed a credential value")
		}
	}
}

func TestValidateFingerprintAcceptsPinnedFormatsOnly(t *testing.T) {
	for _, fingerprint := range []string{
		"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"sha256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99:aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99:aa",
	} {
		if err := ValidatePinnedFingerprint(fingerprint); err != nil {
			t.Errorf("expected fingerprint %q to be accepted: %v", fingerprint, err)
		}
	}
	for _, fingerprint := range []string{"", "changed-key", "SHA256:not base64!", "aa:bb"} {
		if err := ValidatePinnedFingerprint(fingerprint); err == nil {
			t.Errorf("expected fingerprint %q to be rejected", fingerprint)
		}
	}
}
