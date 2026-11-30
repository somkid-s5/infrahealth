package oracle

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

type oracleGoldenFixture struct {
	Name       string               `json:"name"`
	Queries    map[string][]Row     `json:"queries"`
	Errors     map[string]string    `json:"errors"`
	Filesystem map[string]string    `json:"filesystem"`
	SSHError   string               `json:"sshError"`
	Expected   oracleGoldenExpected `json:"expected"`
}

type oracleGoldenExpected struct {
	Status       HealthStatus `json:"status"`
	DatabaseName string       `json:"databaseName"`
	Tablespaces  int          `json:"tablespaces"`
	FRAPercent   float64      `json:"fraPercent"`
	Filesystems  int          `json:"filesystems"`
}

func TestSanitizedOracleGoldenScenarios(t *testing.T) {
	for _, fixtureName := range []string{"healthy.json", "partial-privilege.json", "ssh-unavailable.json"} {
		t.Run(fixtureName, func(t *testing.T) {
			fixture := readOracleFixture(t, fixtureName)
			target := testTarget()
			database := &fakeDatabase{rows: fixture.Queries, errorsByQuery: map[string]error{}}
			for query, kind := range fixture.Errors {
				database.errorsByQuery[query] = ProbeError{Kind: ErrorKind(kind), Err: errors.New("sanitized adapter diagnostic")}
			}
			checker := NewChecker(Dependencies{
				Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) { return database, nil }),
				Listener: ListenerProbeFunc(func(context.Context, string, int) error { return nil }),
				SSH: SSHConnectorFunc(func(context.Context, SSHConfig, SSHCredential) (SSHSession, error) {
					if fixture.SSHError != "" {
						return nil, ProbeError{Kind: ErrorUnavailable, Err: errors.New("sanitized SSH failure")}
					}
					return &goldenSSHSession{outputs: fixture.Filesystem}, nil
				}),
				Now: func() time.Time { return time.Date(2026, 9, 16, 9, 14, 0, 0, time.UTC) },
			})
			result := checker.Run(context.Background(), target, Credentials{})
			if result.Status != fixture.Expected.Status {
				t.Fatalf("status changed: got %s want %s; result=%+v", result.Status, fixture.Expected.Status, result)
			}
			if result.Measurements.Database == nil || result.Measurements.Database.DatabaseName != fixture.Expected.DatabaseName {
				t.Fatalf("database identity changed: %+v", result.Measurements.Database)
			}
			if len(result.Measurements.Tablespaces) != fixture.Expected.Tablespaces || len(result.Measurements.Filesystems) != fixture.Expected.Filesystems {
				t.Fatalf("partial measurements changed: tablespaces=%d filesystems=%d", len(result.Measurements.Tablespaces), len(result.Measurements.Filesystems))
			}
			if result.Measurements.FRA == nil || result.Measurements.FRA.UsedPercent != fixture.Expected.FRAPercent {
				t.Fatalf("FRA measurement changed: %+v", result.Measurements.FRA)
			}
		})
	}
}

func readOracleFixture(t *testing.T, name string) oracleGoldenFixture {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not locate golden test")
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(source), "..", "..", "..", "testdata", "oracle", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var fixture oracleGoldenFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("decode fixture %s: %v", name, err)
	}
	return fixture
}

type goldenSSHSession struct {
	outputs map[string]string
}

func (s *goldenSSHSession) ReadFilesystem(_ context.Context, path string) (string, error) {
	return s.outputs[path], nil
}
func (s *goldenSSHSession) Close() error { return nil }
