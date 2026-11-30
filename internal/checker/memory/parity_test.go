package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type parityManifest struct {
	Cases []struct {
		Fixture        string `json:"fixture"`
		Platform       string `json:"platform"`
		ExpectedStatus Status `json:"expected_status"`
	} `json:"cases"`
}

func TestSanitizedParityFixturesKeepLegacyMemorySemantics(t *testing.T) {
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	fixtureRoot := filepath.Join(filepath.Dir(filename), "..", "..", "..", "testdata", "memory")
	manifestBytes, err := os.ReadFile(filepath.Join(fixtureRoot, "parity.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest parityManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, parityCase := range manifest.Cases {
		parityCase := parityCase
		t.Run(parityCase.Fixture, func(t *testing.T) {
			bytes, err := os.ReadFile(filepath.Join(fixtureRoot, parityCase.Fixture))
			if err != nil {
				t.Fatal(err)
			}
			target := Target{ID: "fixture", Name: "fixture", Host: "192.0.2.10", OS: parityCase.Platform}
			var result Result
			switch parityCase.Platform {
			case "windows":
				result, err = ParseWindowsMemoryOutput(string(bytes), target)
			case "linux":
				result, err = ParseLinuxMemoryOutput(string(bytes), target)
			default:
				t.Fatalf("unsupported fixture platform %q", parityCase.Platform)
			}
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != parityCase.ExpectedStatus {
				t.Fatalf("fixture status = %q, want %q; result=%#v", result.Status, parityCase.ExpectedStatus, result)
			}
		})
	}
}
