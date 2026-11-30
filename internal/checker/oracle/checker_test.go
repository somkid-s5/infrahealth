package oracle

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRunOverlapsDatabaseAndSSHCollection(t *testing.T) {
	dbStarted := make(chan struct{})
	sshStarted := make(chan struct{})
	overlapped := false
	database := &fakeDatabase{rows: map[string][]Row{}}
	ssh := &fakeSSHSession{outputs: map[string]string{"/u01": "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/u01 1048576 524288 524288 50% /u01"}}
	checker := NewChecker(Dependencies{
		Listener: ListenerProbeFunc(func(context.Context, string, int) error { return nil }),
		Database: DatabaseConnectorFunc(func(ctx context.Context, _ Target, _ DatabaseCredential) (Database, error) {
			close(dbStarted)
			select {
			case <-sshStarted:
				overlapped = true
				return database, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}),
		SSH: SSHConnectorFunc(func(ctx context.Context, _ SSHConfig, _ SSHCredential) (SSHSession, error) {
			select {
			case <-dbStarted:
				close(sshStarted)
				return ssh, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}),
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result := checker.Run(ctx, testTarget(), Credentials{})
	if !overlapped || len(result.Measurements.Filesystems) != 1 {
		t.Fatalf("database and SSH should overlap and retain the filesystem result: %+v", result)
	}
}

func TestRunPreservesDatabaseMeasurementsWhenSSHFails(t *testing.T) {
	target := testTarget()
	database := &fakeDatabase{rows: map[string][]Row{
		"identity":    {{"BANNER": "Oracle Database 19c"}},
		"instance":    {{"INSTANCE_NAME": "orcl1", "STATUS": "OPEN", "DATABASE_STATUS": "NORMAL", "VERSION": "19.18"}},
		"database":    {{"NAME": "ORCL", "OPEN_MODE": "READ WRITE", "DATABASE_ROLE": "PRIMARY", "CDB": "YES"}},
		"containers":  {{"CON_ID": 2, "NAME": "APP", "OPEN_MODE": "READ WRITE", "RESTRICTED": "NO"}},
		"tablespaces": {{"TABLESPACE_NAME": "USERS", "USED_PERCENT": 40.0, "STATUS": "ONLINE"}},
		"fra":         {{"NAME": "+RECO", "SPACE_LIMIT": 1000, "SPACE_USED": 300, "SPACE_RECLAIMABLE": 0, "NUMBER_OF_FILES": 2}},
		"accounts":    {{"USERNAME": "APP_OWNER", "ACCOUNT_STATUS": "OPEN", "EXPIRY_DATE": "2026-12-31", "PROFILE": "APP"}},
	}}
	checker := NewChecker(Dependencies{
		Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) { return database, nil }),
		Listener: ListenerProbeFunc(func(context.Context, string, int) error { return nil }),
		SSH: SSHConnectorFunc(func(context.Context, SSHConfig, SSHCredential) (SSHSession, error) {
			return nil, ProbeError{Kind: ErrorUnavailable, Err: errors.New("ssh password=not-a-result-secret")}
		}),
		Now: func() time.Time { return time.Date(2026, 9, 16, 9, 14, 0, 0, time.UTC) },
	})

	result := checker.Run(context.Background(), target, Credentials{Database: DatabaseCredential{Username: "db-user", Password: "db-secret"}, SSH: SSHCredential{Username: "ssh-user", Password: "ssh-secret"}})
	if result.Measurements.Database == nil || result.Measurements.Database.DatabaseName != "ORCL" {
		t.Fatalf("database measurements were discarded: %+v", result.Measurements)
	}
	if result.Status != StatusUnknown {
		t.Fatalf("expected partial SSH failure to be UNKNOWN, got %s", result.Status)
	}
	if !result.Partial || len(result.Diagnostics) == 0 {
		t.Fatalf("expected visible partial diagnostic: %+v", result)
	}
	serialized, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"db-secret", "ssh-secret", "not-a-result-secret"} {
		if strings.Contains(string(serialized), secret) {
			t.Fatalf("secret leaked into result: %q", secret)
		}
	}
}

func TestRunPreservesSSHMeasurementsWhenDatabaseProbeLacksPrivilege(t *testing.T) {
	target := testTarget()
	database := &fakeDatabase{rows: map[string][]Row{
		"identity":    {{"BANNER": "Oracle Database 19c"}},
		"instance":    {{"INSTANCE_NAME": "orcl1", "STATUS": "OPEN", "DATABASE_STATUS": "NORMAL"}},
		"database":    {{"NAME": "ORCL", "OPEN_MODE": "READ WRITE", "DATABASE_ROLE": "PRIMARY"}},
		"containers":  {{"CON_ID": 2, "NAME": "APP", "OPEN_MODE": "READ WRITE"}},
		"tablespaces": nil,
		"fra":         {{"NAME": "+RECO", "SPACE_LIMIT": 1000, "SPACE_USED": 300}},
		"accounts":    nil,
	}, errorsByQuery: map[string]error{
		"tablespaces": ProbeError{Kind: ErrorPrivilege, Err: errors.New("ORA-00942")},
		"accounts":    ProbeError{Kind: ErrorPrivilege, Err: errors.New("ORA-00942")},
	}}
	ssh := &fakeSSHSession{outputs: map[string]string{"/u01": "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/u01 1048576 524288 524288 50% /u01"}}
	checker := NewChecker(Dependencies{
		Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) { return database, nil }),
		Listener: ListenerProbeFunc(func(context.Context, string, int) error { return nil }),
		SSH:      SSHConnectorFunc(func(context.Context, SSHConfig, SSHCredential) (SSHSession, error) { return ssh, nil }),
		Now:      func() time.Time { return time.Date(2026, 9, 16, 9, 14, 0, 0, time.UTC) },
	})

	result := checker.Run(context.Background(), target, Credentials{})
	if len(result.Measurements.Filesystems) != 1 {
		t.Fatalf("SSH filesystem measurement was discarded: %+v", result.Measurements.Filesystems)
	}
	if result.Status != StatusUnknown {
		t.Fatalf("privilege loss should be visible as UNKNOWN, got %s", result.Status)
	}
	if len(result.Measurements.Tablespaces) != 0 || result.Measurements.Database == nil {
		t.Fatalf("successful measurements changed unexpectedly: %+v", result.Measurements)
	}
}

func TestRunKeepsCollectingAfterOneOperationTimesOut(t *testing.T) {
	target := testTarget()
	target.Timeout = 20 * time.Millisecond
	database := &timeoutIsolatedOracleDatabase{fakeDatabase: &fakeDatabase{rows: map[string][]Row{
		"identity":    {{"BANNER": "Oracle Database 19c"}},
		"instance":    {{"INSTANCE_NAME": "orcl1", "STATUS": "OPEN", "DATABASE_STATUS": "NORMAL"}},
		"database":    {{"NAME": "ORCL", "OPEN_MODE": "READ WRITE", "DATABASE_ROLE": "PRIMARY"}},
		"containers":  {{"CON_ID": 2, "NAME": "APP", "OPEN_MODE": "READ WRITE"}},
		"tablespaces": {{"TABLESPACE_NAME": "USERS", "USED_PERCENT": 40.0, "STATUS": "ONLINE"}},
		"fra":         {{"NAME": "+RECO", "SPACE_LIMIT": 1000, "SPACE_USED": 300}},
		"accounts":    {{"USERNAME": "APP_OWNER", "ACCOUNT_STATUS": "OPEN", "EXPIRY_DATE": "2026-12-31", "PROFILE": "APP"}},
	}}}
	ssh := &contextAwareFakeSSHSession{output: "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/u01 1048576 524288 524288 50% /u01"}
	checker := NewChecker(Dependencies{
		Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) { return database, nil }),
		Listener: ListenerProbeFunc(func(context.Context, string, int) error { return nil }),
		SSH:      SSHConnectorFunc(func(context.Context, SSHConfig, SSHCredential) (SSHSession, error) { return ssh, nil }),
	})
	result := checker.Run(context.Background(), target, Credentials{})
	if result.Status != StatusUnknown || !result.Partial {
		t.Fatalf("the timed-out FRA query should remain visible as UNKNOWN: %+v", result)
	}
	if len(result.Measurements.Accounts) != 1 || len(result.Measurements.Filesystems) != 1 {
		t.Fatalf("later database and SSH operations were cancelled with the earlier query: accounts=%+v filesystems=%+v", result.Measurements.Accounts, result.Measurements.Filesystems)
	}
	accountEvidence, filesystemEvidence := false, false
	for _, evidence := range result.Evidence {
		accountEvidence = accountEvidence || evidence.Name == string(QueryAccounts)
		filesystemEvidence = filesystemEvidence || evidence.Name == string(FixedFilesystemUsage)
	}
	if !accountEvidence || !filesystemEvidence {
		t.Fatalf("later operations were not recorded as collected evidence: %+v", result.Evidence)
	}
}

func TestCollectSSHReadsAllPhysicalFilesystemsWhenNoPathsAreConfigured(t *testing.T) {
	target := testTarget()
	target.Filesystems = nil
	target.Filesystem = nil
	ssh := &fakeAllFilesystemSSHSession{output: `Filesystem 1024-blocks Used Available Capacity Mounted on
/dev/mapper/root 1048576 524288 524288 50% /
/dev/mapper/u01 2097152 1887436 209716 90% /u01
tmpfs 1024 128 896 13% /run`}
	checker := NewChecker(Dependencies{
		SSH: SSHConnectorFunc(func(context.Context, SSHConfig, SSHCredential) (SSHSession, error) { return ssh, nil }),
	})
	var result Result
	status := checker.collectSSH(context.Background(), &result, target, SSHCredential{})
	if status != StatusOK || result.Partial {
		t.Fatalf("all-filesystem collection was not healthy: status=%s result=%+v", status, result)
	}
	if len(result.Measurements.Filesystems) != 2 || len(result.Evidence) != 1 || result.Evidence[0].Name != string(FixedFilesystemUsageAll) {
		t.Fatalf("expected all physical filesystems and fixed-command evidence, got %+v", result)
	}
}

func TestCollectSSHReportsUnknownWhenAllFilesystemOperationIsUnavailable(t *testing.T) {
	target := testTarget()
	target.Filesystems = nil
	target.Filesystem = nil
	checker := NewChecker(Dependencies{
		SSH: SSHConnectorFunc(func(context.Context, SSHConfig, SSHCredential) (SSHSession, error) {
			return &fakeSSHSession{}, nil
		}),
	})
	var result Result
	if status := checker.collectSSH(context.Background(), &result, target, SSHCredential{}); status != StatusUnknown {
		t.Fatalf("missing filesystem operation was incorrectly treated as healthy: %s", status)
	}
	if !result.Partial || len(result.Diagnostics) == 0 || len(result.Findings) == 0 {
		t.Fatalf("missing filesystem evidence was not made visible: %+v", result)
	}
}

func TestTablespaceQueryUsesCompiledFallbackWhenPrimaryFails(t *testing.T) {
	now := time.Date(2026, 9, 24, 8, 0, 0, 0, time.UTC)
	database := &fakeDatabase{
		rows: map[string][]Row{
			"identity":                       {{"BANNER": "Oracle Database 19c"}},
			"instance":                       {{"INSTANCE_NAME": "orcl1", "STATUS": "OPEN", "DATABASE_STATUS": "ACTIVE"}},
			"database":                       {{"NAME": "ORCL", "OPEN_MODE": "READ WRITE", "DATABASE_ROLE": "PRIMARY"}},
			"containers":                     {{"CON_ID": 2, "NAME": "APP", "OPEN_MODE": "READ WRITE"}},
			string(QueryTablespacesFallback): {{"TABLESPACE_NAME": "USERS", "USED_PERCENT": 40.0}},
			"fra":                            {{"NAME": "+RECO", "SPACE_LIMIT": 1000, "SPACE_USED": 300}},
			"accounts":                       {{"USERNAME": "APP_OWNER", "ACCOUNT_STATUS": "OPEN", "EXPIRY_DATE": now.AddDate(0, 0, 60), "PROFILE": "APP"}},
		},
		errorsByQuery: map[string]error{
			string(QueryTablespaces): ProbeError{Kind: ErrorPrivilege, Err: errors.New("view unavailable")},
		},
	}
	checker := NewChecker(Dependencies{
		Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) { return database, nil }),
		Now:      func() time.Time { return now },
	})
	var result Result
	statuses := checker.collectDatabase(context.Background(), &result, testTarget(), DatabaseCredential{})
	if got := WorstStatus(statuses...); got != StatusOK {
		t.Fatalf("successful compatibility fallback should keep collection healthy, got %s: %+v", got, result)
	}
	if result.Partial || len(result.Measurements.Tablespaces) != 1 || result.Measurements.Tablespaces[0].UsedPercent != 40 {
		t.Fatalf("fallback did not preserve the tablespace measurement: %+v", result)
	}
	if len(result.Diagnostics) != 0 {
		t.Fatalf("successful fallback should not leave an unresolved diagnostic: %+v", result.Diagnostics)
	}
	fallbackEvidence := false
	for _, evidence := range result.Evidence {
		if evidence.Name == string(QueryTablespacesFallback) {
			fallbackEvidence = true
		}
	}
	if !fallbackEvidence {
		t.Fatalf("fallback execution was not recorded in evidence: %+v", result.Evidence)
	}
}

func TestTablespaceQueryReportsUnknownWhenPrimaryAndFallbackFail(t *testing.T) {
	database := &fakeDatabase{errorsByQuery: map[string]error{
		string(QueryTablespaces):         ProbeError{Kind: ErrorPrivilege, Err: errors.New("primary unavailable")},
		string(QueryTablespacesFallback): ProbeError{Kind: ErrorPrivilege, Err: errors.New("fallback unavailable")},
	}}
	checker := NewChecker(Dependencies{
		Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) { return database, nil }),
	})
	var result Result
	statuses := checker.collectDatabase(context.Background(), &result, testTarget(), DatabaseCredential{})
	if got := WorstStatus(statuses...); got != StatusUnknown {
		t.Fatalf("failed primary and fallback should remain visible as UNKNOWN, got %s", got)
	}
	if len(result.Diagnostics) == 0 || result.Diagnostics[0].Stage != "database.query.tablespaces" || result.Diagnostics[0].Code != string(ErrorPrivilege) {
		t.Fatalf("combined query failure lost its safe diagnostic: %+v", result.Diagnostics)
	}
}

func TestTestConnectionIsReadOnlyAndDoesNotExposeSecrets(t *testing.T) {
	target := testTarget()
	database := &fakeDatabase{rows: map[string][]Row{"minimal": {{"HEALTH_CHECK": 1}}}}
	checker := NewChecker(Dependencies{
		Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) { return database, nil }),
		Listener: ListenerProbeFunc(func(context.Context, string, int) error { return nil }),
	})
	connection := checker.TestConnection(context.Background(), target, Credentials{Database: DatabaseCredential{Username: "user", Password: "secret"}})
	if connection.Status != StatusOK || !connection.ListenerReachable || !connection.DatabaseReachable || !connection.MinimalQueryOK {
		t.Fatalf("unexpected successful connection result: %+v", connection)
	}
	if database.queryCount != 1 || database.queries[0].SQL != "SELECT 1 AS health_check FROM dual" {
		t.Fatalf("connection test did not use exactly the compiled minimal query: %+v", database.queries)
	}
}

func TestTestConnectionDoesNotRequireSSHEnrollmentOrFilesystemConfiguration(t *testing.T) {
	target := testTarget()
	target.SSH.PinnedFingerprint = ""
	target.Filesystems = []FilesystemConfig{{Path: "relative/path", CapacityGB: 0}}
	database := &fakeDatabase{rows: map[string][]Row{"minimal": {{"HEALTH_CHECK": 1}}}}
	checker := NewChecker(Dependencies{
		Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) { return database, nil }),
		Listener: ListenerProbeFunc(func(context.Context, string, int) error { return nil }),
	})
	connection := checker.TestConnection(context.Background(), target, Credentials{Database: DatabaseCredential{Username: "user", Password: "secret"}})
	if connection.Status != StatusOK || !connection.ListenerReachable || !connection.DatabaseReachable || !connection.MinimalQueryOK {
		t.Fatalf("database-only connection test was blocked by SSH/filesystem settings: %+v", connection)
	}
	if database.queryCount != 1 || database.queries[0].ID != QueryMinimal {
		t.Fatalf("connection test queried more than the compiled minimal probe: %+v", database.queries)
	}
}

func testTarget() Target {
	return Target{
		ID:                  "ora-01",
		Name:                "Oracle 01",
		Host:                "db01.example.internal",
		Port:                1521,
		ServiceName:         "ORCL",
		CredentialProfileID: "db-profile",
		Timeout:             time.Second,
		Thresholds:          DefaultThresholds(),
		SSH:                 &SSHConfig{Host: "db01.example.internal", Port: 22, CredentialProfileID: "ssh-profile", PinnedFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="},
		Filesystems:         []FilesystemConfig{{Path: "/u01", CapacityGB: 1}},
	}
}

type fakeDatabase struct {
	rows          map[string][]Row
	errorsByQuery map[string]error
	queries       []QuerySpec
	queryCount    int
}

func (f *fakeDatabase) Ping(context.Context) error { return nil }
func (f *fakeDatabase) Query(_ context.Context, query QuerySpec) ([]Row, error) {
	f.queries = append(f.queries, query)
	f.queryCount++
	for _, spec := range DefaultQuerySpecs() {
		if spec.ID == query.ID && spec.SQL == query.SQL {
			if err := f.errorsByQuery[string(spec.ID)]; err != nil {
				return nil, err
			}
			return f.rows[string(spec.ID)], nil
		}
	}
	return nil, errors.New("unexpected query")
}
func (f *fakeDatabase) Close() error { return nil }

type fakeSSHSession struct {
	outputs map[string]string
}

func (f *fakeSSHSession) ReadFilesystem(_ context.Context, path string) (string, error) {
	return f.outputs[path], nil
}
func (f *fakeSSHSession) Close() error { return nil }

type timeoutIsolatedOracleDatabase struct {
	*fakeDatabase
}

func (f *timeoutIsolatedOracleDatabase) Query(ctx context.Context, query QuerySpec) ([]Row, error) {
	if query.ID == QueryFRA {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return f.fakeDatabase.Query(ctx, query)
}

type contextAwareFakeSSHSession struct {
	output string
}

func (f *contextAwareFakeSSHSession) ReadFilesystem(ctx context.Context, _ string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return f.output, nil
}
func (f *contextAwareFakeSSHSession) Close() error { return nil }

type fakeAllFilesystemSSHSession struct {
	output string
}

func (f *fakeAllFilesystemSSHSession) ReadFilesystem(context.Context, string) (string, error) {
	return "", nil
}
func (f *fakeAllFilesystemSSHSession) ReadAllFilesystems(context.Context) (string, error) {
	return f.output, nil
}
func (f *fakeAllFilesystemSSHSession) Close() error { return nil }
