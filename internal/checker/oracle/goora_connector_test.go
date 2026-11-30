package oracle

import (
	"context"
	"strings"
	"testing"

	goora "github.com/sijms/go-ora/v2"
)

func TestPureGoConnectorValidatesWithoutLeakingCredentialMaterial(t *testing.T) {
	const marker = "oracle-secret-marker"
	connector := NewPureGoDatabaseConnector(CompiledQueryCatalog{})
	_, err := connector.Connect(context.Background(), Target{Host: "", Port: 1521, ServiceName: "XE"}, DatabaseCredential{Username: "reader", Password: marker})
	if err == nil {
		t.Fatal("expected invalid endpoint to be rejected")
	}
	if strings.Contains(err.Error(), marker) {
		t.Fatalf("connector error leaked credential material: %q", err)
	}
}

func TestPureGoConnectorRejectsMissingDatabaseIdentity(t *testing.T) {
	connector := NewPureGoDatabaseConnector(CompiledQueryCatalog{})
	_, err := connector.Connect(context.Background(), Target{Host: "db.example", Port: 1521}, DatabaseCredential{Username: "reader"})
	if err == nil {
		t.Fatal("expected service name/SID validation error")
	}
}

func TestPureGoConnectorBuildsRequiredOracleNetworkSecurityPolicy(t *testing.T) {
	dsn := buildPureGoConnectionString(Target{Host: "db.example", Port: 1521, ServiceName: "XE"}, DatabaseCredential{Username: "reader", Password: "secret"})
	config, err := goora.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}
	if config.EncServiceLevel != 3 || config.IntServiceLevel != 3 {
		t.Fatalf("Oracle network security policy = encryption %d, integrity %d; want required/required", config.EncServiceLevel, config.IntServiceLevel)
	}
	if strings.Contains(dsn, "OPTIONS") || strings.Contains(dsn, "options") {
		t.Fatalf("DSN exposed an arbitrary options escape hatch: %q", dsn)
	}
}
