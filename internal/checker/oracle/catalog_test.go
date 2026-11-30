package oracle

import (
	"context"
	"strings"
	"testing"
)

func TestDefaultCatalogIsCompiledSelectOnly(t *testing.T) {
	catalog, err := CompileQueryCatalog(DefaultQuerySpecs())
	if err != nil {
		t.Fatalf("compile default catalog: %v", err)
	}

	if got := len(catalog.IDs()); got < 7 {
		t.Fatalf("expected the database health catalog to cover all probes, got %d entries", got)
	}
	if fallback, ok := catalog.Lookup(QueryTablespacesFallback); !ok || fallback.ID != QueryTablespacesFallback {
		t.Fatal("default catalog is missing the compatibility tablespace query")
	}
	for _, id := range catalog.IDs() {
		spec, ok := catalog.Lookup(id)
		if !ok {
			t.Fatalf("catalog lost query %q", id)
		}
		if err := ValidateSelectOnly(spec.SQL); err != nil {
			t.Errorf("catalog query %q is not SELECT-only: %v", id, err)
		}
	}
}

func TestTablespaceMetricsProjectionUsesRealViewColumns(t *testing.T) {
	for _, spec := range DefaultQuerySpecs() {
		if spec.ID != QueryTablespaces {
			continue
		}
		// These columns belong to DBA_TABLESPACES, not DBA_TABLESPACE_USAGE_METRICS.
		// Selecting them returns ORA-00904 and invokes an expensive fallback.
		upper := strings.ToUpper(spec.SQL)
		for _, invalid := range []string{"STATUS", "CONTENTS", "EXTENT_MANAGEMENT"} {
			if strings.Contains(upper, invalid) {
				t.Fatalf("metrics query selects unavailable column %s", invalid)
			}
		}
	}
}

func TestAccountsQueryUsesLegacyPasswordPolicy(t *testing.T) {
	var accounts QuerySpec
	for _, spec := range DefaultQuerySpecs() {
		if spec.ID == QueryAccounts {
			accounts = spec
			break
		}
	}
	if accounts.ID != QueryAccounts {
		t.Fatal("default catalog is missing the accounts query")
	}

	normalized := strings.ToUpper(strings.Join(strings.Fields(accounts.SQL), " "))
	if strings.Contains(normalized, "ORACLE_MAINTAINED") {
		t.Fatal("accounts query must use the legacy username exclusion policy")
	}
	for _, username := range []string{"SYS", "SYSTEM", "REMOTE_SCHEDULER_AGENT", "ORDSYS"} {
		if !strings.Contains(normalized, "'"+username+"'") {
			t.Fatalf("accounts query does not exclude legacy system account %q: %s", username, accounts.SQL)
		}
	}
	for _, column := range []string{"EXPIRY_DATE", "LOCK_DATE", "PROFILE"} {
		if !strings.Contains(normalized, column) {
			t.Fatalf("accounts query does not select %s: %s", column, accounts.SQL)
		}
	}
}

func TestSelectOnlyRejectsWritesAndMultiStatementSQL(t *testing.T) {
	for _, statement := range []string{
		"DELETE FROM dba_users",
		"UPDATE v$database SET open_mode = 'READ WRITE'",
		"INSERT INTO audit_log(message) VALUES ('bad')",
		"MERGE INTO accounts a USING dual d ON (1 = 1) WHEN MATCHED THEN UPDATE SET a.name = 'bad'",
		"ALTER SYSTEM CHECKPOINT",
		"BEGIN dbms_lock.sleep(1); END;",
		"SELECT 1 FROM dual; DELETE FROM audit_log",
	} {
		if err := ValidateSelectOnly(statement); err == nil {
			t.Errorf("expected statement to be rejected: %q", statement)
		}
	}

	for _, statement := range []string{
		"SELECT 1 FROM dual",
		"  select name from v$database  ",
		"WITH current_db AS (SELECT name FROM v$database) SELECT name FROM current_db",
	} {
		if err := ValidateSelectOnly(statement); err != nil {
			t.Errorf("expected read-only statement to be accepted: %q: %v", statement, err)
		}
	}
}

func TestCatalogHasNoArbitrarySQLEntryPoint(t *testing.T) {
	catalog, err := CompileQueryCatalog(DefaultQuerySpecs())
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := catalog.Lookup(QueryID("SELECT password FROM users")); ok {
		t.Fatal("arbitrary SQL was accepted as a catalog identifier")
	}
	if _, ok := catalog.SQL(QueryID("SELECT password FROM users")); ok {
		t.Fatal("arbitrary SQL was returned by the catalog")
	}

	// The compiled catalog returns a copy, so a caller cannot mutate the
	// executable query set after validation.
	specs := catalog.Specs()
	specs[0].SQL = "DELETE FROM important_table"
	original, ok := catalog.Lookup(specs[0].ID)
	if !ok || strings.HasPrefix(strings.TrimSpace(strings.ToUpper(original.SQL)), "DELETE") {
		t.Fatal("compiled catalog was mutable through Specs")
	}
}

func TestSQLAdapterRejectsSelectOutsideCompiledCatalog(t *testing.T) {
	catalog, err := CompileQueryCatalog(DefaultQuerySpecs())
	if err != nil {
		t.Fatal(err)
	}
	adapter := SQLDatabaseAdapter{catalog: catalog}
	for _, query := range []QuerySpec{
		{ID: QueryID("SELECT 1 FROM dual"), SQL: "SELECT 1 FROM dual"},
		{ID: catalog.IDs()[0], SQL: "SELECT password FROM users"},
	} {
		if _, err := adapter.Query(context.Background(), query); err == nil {
			t.Fatalf("expected query outside the compiled catalog to be rejected: %#v", query)
		}
	}
}
