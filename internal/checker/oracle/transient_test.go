package oracle

import (
	"context"
	goora "github.com/sijms/go-ora/v2"
	"testing"
	"time"
)

func TestConfiguredTimeoutReachesOracleDriver(t *testing.T) {
	config, err := goora.ParseConfig(buildPureGoConnectionString(Target{Host: "db.example", Port: 1521, ServiceName: "XE", Timeout: 90 * time.Second}, DatabaseCredential{Username: "reader"}))
	if err != nil {
		t.Fatal(err)
	}
	if config.SessionInfo.Timeout != 90*time.Second {
		t.Fatalf("driver timeout = %s, want configured 90s", config.SessionInfo.Timeout)
	}
}

func TestTransientDatabaseConnectIsRetriedWithFreshConnection(t *testing.T) {
	calls := 0
	checker := NewChecker(Dependencies{Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) {
		calls++
		if calls == 1 {
			return nil, ProbeError{Kind: ErrorTimeout}
		}
		return &fakeDatabase{rows: map[string][]Row{}}, nil
	})})
	result := Result{}
	checker.collectDatabase(context.Background(), &result, testTarget(), DatabaseCredential{})
	if calls != 2 {
		t.Fatalf("connection attempts = %d, want 2 after transient timeout", calls)
	}
	for _, d := range result.Diagnostics {
		if d.Stage == "database.connect" {
			t.Fatalf("recovered connection still reported unavailable: %+v", d)
		}
	}
}

func TestDatabaseAuthenticationFailureIsNotRetried(t *testing.T) {
	calls := 0
	checker := NewChecker(Dependencies{Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) {
		calls++
		return nil, ProbeError{Kind: ErrorAuthentication}
	})})
	result := Result{}
	checker.collectDatabase(context.Background(), &result, testTarget(), DatabaseCredential{})
	if calls != 1 || !result.Partial {
		t.Fatalf("authentication attempts=%d partial=%v", calls, result.Partial)
	}
}

type onceTimedOutDatabase struct {
	*fakeDatabase
	failed bool
	closed bool
}

func (d *onceTimedOutDatabase) Query(ctx context.Context, q QuerySpec) ([]Row, error) {
	if q.ID == QueryFRA && !d.failed {
		d.failed = true
		return nil, context.DeadlineExceeded
	}
	return d.fakeDatabase.Query(ctx, q)
}
func (d *onceTimedOutDatabase) Close() error { d.closed = true; return nil }
func TestQueryTimeoutReconnectsAndRetainsSuccessfulMeasurements(t *testing.T) {
	rows := map[string][]Row{"instance": {{"INSTANCE_NAME": "ORCL", "STATUS": "OPEN", "DATABASE_STATUS": "NORMAL"}}, "database": {{"NAME": "ORCL", "OPEN_MODE": "READ WRITE", "DATABASE_ROLE": "PRIMARY"}}, "containers": {{"CON_ID": 1, "NAME": "CDB$ROOT", "OPEN_MODE": "READ WRITE"}}, "identity": {{"BANNER": "Oracle"}}, "tablespaces": {{"TABLESPACE_NAME": "USERS", "USED_PERCENT": 42.0}}, "fra": {{"NAME": "FRA", "SPACE_LIMIT": 1000, "SPACE_USED": 200}}}
	first := &onceTimedOutDatabase{fakeDatabase: &fakeDatabase{rows: rows}}
	calls := 0
	checker := NewChecker(Dependencies{Database: DatabaseConnectorFunc(func(context.Context, Target, DatabaseCredential) (Database, error) {
		calls++
		if calls == 1 {
			return first, nil
		}
		return &fakeDatabase{rows: rows}, nil
	})})
	result := Result{}
	checker.collectDatabase(context.Background(), &result, testTarget(), DatabaseCredential{})
	if calls != 2 || !first.closed || result.Partial || result.Measurements.FRA == nil || len(result.Measurements.Tablespaces) != 1 {
		t.Fatalf("calls=%d closed=%v result=%+v", calls, first.closed, result)
	}
}
