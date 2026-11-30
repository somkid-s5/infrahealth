package checkerbridge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infrahealth/desktop/internal/checker/hardware"
	"github.com/infrahealth/desktop/internal/checker/memory"
	"github.com/infrahealth/desktop/internal/checker/oracle"
	"github.com/infrahealth/desktop/internal/credential"
	"github.com/infrahealth/desktop/internal/domain"
)

func TestFeatureCheckersCoverEveryInfrastructureHealthChecker(t *testing.T) {
	checkers := FeatureCheckers()
	for _, key := range []domain.CheckerKey{
		domain.CheckerMemory,
		domain.CheckerActiveDirectory,
		domain.CheckerOracle,
		domain.CheckerHardware,
		domain.CheckerServiceChecks,
	} {
		checker, ok := checkers[key]
		if !ok || checker.Metadata().Key != key {
			t.Fatalf("checker %q is not registered: %#v", key, checker)
		}
	}
}

func TestMemoryResultOmitsMeasurementsWhenCollectionFailed(t *testing.T) {
	result := memoryResult(domain.RunRequest{}, memory.Result{Status: memory.StatusUnknown, Summary: "Memory evidence could not be collected"}, nil)
	if len(result.Measurements) != 0 {
		t.Fatalf("failed collection emitted fabricated measurements: %#v", result.Measurements)
	}
	for _, status := range []memory.Status{memory.StatusCritical, memory.StatusUnknown} {
		result = memoryResult(domain.RunRequest{}, memory.Result{Status: status, Measurements: memory.MemoryMeasurements{TotalBytes: 1024, UsedBytes: 1024}}, nil)
		if len(result.Measurements) != 7 || result.Measurements[3].Value != int64(0) {
			t.Fatalf("real zero free memory must be retained, status %s: %#v", status, result.Measurements)
		}
	}
}

func TestHardwareResultPersistsVendorModelAndPlatform(t *testing.T) {
	started := time.Date(2026, time.October, 8, 8, 0, 0, 0, time.UTC)
	converted := hardwareResult(domain.RunRequest{
		RunID:  "hardware-identity-run",
		Target: domain.Target{ID: "hardware-identity-target"},
	}, started, hardware.HardwareResult{
		CheckerVersion: "hardware/1",
		Vendor:         "HPE",
		Model:          "ProLiant DL380 Gen10",
		Platform:       "iLO Redfish",
		Status:         hardware.StatusOK,
		Summary:        "Hardware inventory collected",
		Collection:     hardware.CollectionMetadata{Method: "Redfish"},
		StartedAt:      started,
		CompletedAt:    started.Add(time.Second),
		Duration:       time.Second,
	})

	measurements := make(map[string]any, len(converted.Measurements))
	for _, measurement := range converted.Measurements {
		measurements[measurement.Name] = measurement.Value
	}
	for name, want := range map[string]string{
		"vendor":   "HPE",
		"model":    "ProLiant DL380 Gen10",
		"platform": "iLO Redfish",
	} {
		if got, ok := measurements[name].(string); !ok || got != want {
			t.Errorf("measurement %q = %v, want %q", name, measurements[name], want)
		}
	}
}

func TestOracleBridgeMapsHostFilesystemAndSeparateSSHConfiguration(t *testing.T) {
	target := domain.Target{
		ID:                  "oracle-bridge",
		Name:                "Oracle",
		CheckerKey:          domain.CheckerOracle,
		Endpoint:            "db.example.invalid:1522",
		CredentialProfileID: "db-profile",
		Configuration: map[string]string{
			"serviceName":              "ORCL",
			"sshHost":                  "host.example.invalid",
			"sshPort":                  "2222",
			"sshCredentialProfileID":   "ssh-profile",
			"sshFingerprint":           "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"filesystemPaths":          "/u01, /u02",
			"filesystemCapacitiesGB":   "512, 1024",
			"filesystemWarningPercent": "75",
		},
	}
	local := oracleTarget(target)
	if local.Host != "db.example.invalid" || local.Port != 1522 || local.ServiceName != "ORCL" {
		t.Fatalf("database target = %#v", local)
	}
	if local.SSH == nil || local.SSH.Host != "host.example.invalid" || local.SSH.Port != 2222 || local.SSH.CredentialProfileID != "ssh-profile" || local.SSH.PinnedFingerprint == "" {
		t.Fatalf("SSH target = %#v", local.SSH)
	}
	if len(local.Filesystems) != 2 || local.Filesystems[0].Path != "/u01" || local.Filesystems[0].CapacityGB != 512 || local.Filesystems[1].CapacityGB != 1024 || local.Thresholds.FilesystemWarningPercent != 75 {
		t.Fatalf("filesystem configuration = %#v", local.Filesystems)
	}
}

func TestOracleBridgeDefaultsSSHHostForImportedPinnedTargetsWithoutFilesystemPaths(t *testing.T) {
	target := domain.Target{
		ID:                  "oracle-legacy-ssh",
		Name:                "Oracle imported target",
		CheckerKey:          domain.CheckerOracle,
		Endpoint:            "db.example.invalid:1521",
		CredentialProfileID: "db-profile",
		Transport:           domain.TransportPolicy{SSHFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="},
		Configuration: map[string]string{
			"serviceName":            "ORCL",
			"sshCredentialProfileID": "ssh-profile",
		},
	}
	local := oracleTarget(target)
	if local.SSH == nil || local.SSH.Host != "db.example.invalid" || local.SSH.CredentialProfileID != "ssh-profile" || local.SSH.PinnedFingerprint == "" {
		t.Fatalf("legacy SSH target was not mapped to the Oracle host: %+v", local.SSH)
	}
	if len(local.Filesystems) != 0 {
		t.Fatalf("test target unexpectedly has configured filesystem paths: %+v", local.Filesystems)
	}
}

func TestOracleBridgeAllowsSavingUnpinnedSSHEnrollmentTarget(t *testing.T) {
	target := domain.Target{
		ID:                  "oracle-enrollment",
		Name:                "Oracle enrollment",
		CheckerKey:          domain.CheckerOracle,
		Endpoint:            "db.example.invalid:1521",
		CredentialProfileID: "db-profile",
		Configuration: map[string]string{
			"serviceName":            "ORCL",
			"timeoutSeconds":         "30",
			"sshHost":                "host.example.invalid",
			"sshCredentialProfileID": "ssh-profile",
			"filesystemPaths":        "/u01",
			"filesystemCapacitiesGB": "100",
		},
	}
	for _, item := range newOracleChecker(nil).Validate(target) {
		if item.Field == "ssh.pinnedFingerprint" {
			t.Fatalf("unpinned enrollment target still rejected by bridge validation: %#v", item)
		}
	}
}

func TestOracleBridgeResolvesSeparateSSHMaterialWithoutChangingDatabaseMaterial(t *testing.T) {
	provider := credential.NewMemoryProvider()
	if err := provider.Put(context.Background(), "ssh-provider-ref", credential.Material{Username: "ssh-reader", Password: "ssh-secret"}); err != nil {
		t.Fatal(err)
	}
	checker := newOracleChecker(provider)
	target := domain.Target{CredentialProfileID: "db-provider-ref", Configuration: map[string]string{"sshCredentialProfileID": "ssh-provider-ref"}}
	sshMaterial, diagnostic := checker.resolveSSHMaterial(context.Background(), target, credential.Material{Username: "db-reader", Password: "db-secret"})
	if diagnostic.present() || sshMaterial.Username != "ssh-reader" || sshMaterial.Password != "ssh-secret" {
		t.Fatalf("SSH material = %#v, diagnostic = %#v", sshMaterial, diagnostic)
	}
	if target.CredentialProfileID != "db-provider-ref" {
		t.Fatal("database credential reference was changed")
	}
}

func TestOracleConnectionTestDoesNotRequireSeparateSSHCredentialMaterial(t *testing.T) {
	provider := credential.NewMemoryProvider()
	if err := provider.Put(context.Background(), "db-provider-ref", credential.Material{Username: "db-reader", Password: "db-secret"}); err != nil {
		t.Fatal(err)
	}
	database := &oracleConnectionTestDatabase{}
	checker := newOracleChecker(provider)
	checker.checker = oracle.NewChecker(oracle.Dependencies{
		Database: oracle.DatabaseConnectorFunc(func(context.Context, oracle.Target, oracle.DatabaseCredential) (oracle.Database, error) {
			return database, nil
		}),
		Listener: oracle.ListenerProbeFunc(func(context.Context, string, int) error { return nil }),
	})
	target := domain.Target{
		ID:                  "oracle-db-only-test",
		Name:                "Oracle database only",
		CheckerKey:          domain.CheckerOracle,
		Endpoint:            "db.example.invalid:1521",
		CredentialProfileID: "db-provider-ref",
		Configuration: map[string]string{
			"serviceName":            "ORCL",
			"timeoutSeconds":         "30",
			"sshHost":                "host.example.invalid",
			"sshPort":                "22",
			"sshCredentialProfileID": "missing-ssh-provider-ref",
		},
	}
	connection := checker.TestConnection(context.Background(), target)
	if connection.Status != domain.StatusOK || connection.CapabilityCode != "" {
		t.Fatalf("Oracle database connection test unexpectedly depended on SSH enrollment: %#v", connection)
	}
	if database.queryCount != 1 {
		t.Fatalf("minimal read-only Oracle query count = %d, want 1", database.queryCount)
	}
}

type oracleConnectionTestDatabase struct {
	queryCount int
}

func (d *oracleConnectionTestDatabase) Ping(context.Context) error { return nil }
func (d *oracleConnectionTestDatabase) Query(_ context.Context, query oracle.QuerySpec) ([]oracle.Row, error) {
	if query.ID != oracle.QueryMinimal {
		return nil, errors.New("unexpected query")
	}
	d.queryCount++
	return []oracle.Row{{"HEALTH_CHECK": 1}}, nil
}
func (d *oracleConnectionTestDatabase) Close() error { return nil }

func TestMemoryBridgeWiresNativeLinuxSSHAndMapsPinnedFingerprint(t *testing.T) {
	target := domain.Target{
		ID:         "memory-linux",
		Name:       "Linux memory",
		CheckerKey: domain.CheckerMemory,
		Endpoint:   "server.example.invalid",
		Configuration: map[string]string{
			"os":   "linux",
			"port": "2222",
		},
		CredentialProfileID: "memory-ssh",
		Transport:           domain.TransportPolicy{SSHFingerprint: "sha256:pinned-memory-host"},
	}
	local := memoryTarget(target)
	if local.OS != "linux" || local.Port != 2222 || local.SSHFingerprint != "sha256:pinned-memory-host" {
		t.Fatalf("memory target = %#v, want Linux SSH target with pin", local)
	}
	checker := newMemoryChecker(nil)
	if checker.checker.Linux.Dialer == nil {
		t.Fatal("Linux memory checker did not receive native SSH dialer")
	}
	if checker.checker.Windows.Runner != nil {
		t.Fatal("Windows memory collector wiring changed unexpectedly")
	}
}

func TestMemoryBridgeFailsClosedWithoutPinnedFingerprint(t *testing.T) {
	target := domain.Target{
		ID:         "memory-unpinned",
		Name:       "Linux memory",
		CheckerKey: domain.CheckerMemory,
		Endpoint:   "127.0.0.1:1",
		Configuration: map[string]string{
			"os": "linux",
		},
	}
	connection := newMemoryChecker(nil).TestConnection(context.Background(), target)
	if connection.Status != domain.StatusUnknown || connection.CapabilityCode != string(memory.ErrorCodeFingerprintRequired) {
		t.Fatalf("connection = %#v, want fail-closed fingerprint-required result", connection)
	}
}

func TestUnsupportedHardwareConfigurationIsAnExplicitUnknown(t *testing.T) {
	checker := FeatureCheckers()[domain.CheckerHardware]
	target := domain.Target{ID: "hardware-1", Name: "controller", CheckerKey: domain.CheckerHardware, Endpoint: "https://192.0.2.10", Configuration: map[string]string{"platform": "unknown-vendor"}}
	connection := checker.TestConnection(context.Background(), target)
	if connection.Status != domain.StatusUnknown || connection.CapabilityCode != "unsupported_platform" {
		t.Fatalf("connection = %#v, want explicit UNKNOWN capability diagnostic", connection)
	}
	result := checker.Run(context.Background(), domain.RunRequest{RunID: "run-1", Target: target}, nil)
	if result.Status != domain.StatusUnknown || !result.Partial || result.Summary == "" || len(result.Findings) != 1 || result.Findings[0].Code != "unsupported_platform" {
		t.Fatalf("result = %#v, want partial UNKNOWN", result)
	}
}

func TestHardwareBridgeSelectsEveryReviewedRESTPlatform(t *testing.T) {
	platforms := []struct {
		name     string
		protocol string
	}{
		{name: "redfish", protocol: "redfish"},
		{name: "ilo-redfish", protocol: "redfish"},
		{name: "xcc-redfish", protocol: "redfish"},
		{name: "ontap", protocol: "rest"},
		{name: "lenovo-de", protocol: "rest"},
		{name: "lenovo-thinksystem", protocol: "rest"},
		{name: "hpe-primera", protocol: "rest"},
		{name: "hpe-3par", protocol: "rest"},
		{name: "oracle-ilom", protocol: "rest"},
		{name: "fabric-os", protocol: "rest"},
	}
	for _, test := range platforms {
		t.Run(test.name, func(t *testing.T) {
			target := domain.Target{
				ID:         "hardware-" + test.name,
				Name:       test.name,
				CheckerKey: domain.CheckerHardware,
				Endpoint:   "https://management.example.invalid",
				Configuration: map[string]string{
					"platform": test.name,
				},
			}
			local, diagnostic := hardwareTarget(target)
			if diagnostic.present() {
				t.Fatalf("diagnostic = %#v, want supported platform", diagnostic)
			}
			if string(local.Protocol) != test.protocol {
				t.Fatalf("protocol = %q, want %q", local.Protocol, test.protocol)
			}
			if adapter := newHardwareAdapter(local, nil, nil); adapter == nil {
				t.Fatalf("platform %q did not select a concrete adapter", test.name)
			}
		})
	}
}

func TestHardwareBridgeMapsPinnedFabricSSHWithoutOpeningNetwork(t *testing.T) {
	target := domain.Target{
		ID:         "fabric-ssh",
		Name:       "Fabric switch",
		CheckerKey: domain.CheckerHardware,
		Endpoint:   "switch.example.invalid:22",
		Configuration: map[string]string{
			"platform": "fabric-os",
			"protocol": "ssh",
		},
		Transport: domain.TransportPolicy{SSHFingerprint: "sha256:pinned-fingerprint"},
	}
	local, diagnostic := hardwareTarget(target)
	if diagnostic.present() {
		t.Fatalf("diagnostic = %#v, want pinned Fabric OS SSH configuration", diagnostic)
	}
	if local.Protocol != hardware.ProtocolSSH || local.SSH.ExpectedFingerprint != "sha256:pinned-fingerprint" {
		t.Fatalf("target = %#v, want SSH with pinned fingerprint", local)
	}
	if _, diagnostic := newHardwareSSHPort(local, credential.Material{}); diagnostic.present() {
		t.Fatalf("SSH port construction diagnostic = %#v, want deferred credential/network validation", diagnostic)
	}
	if adapter := newHardwareAdapter(local, nil, nil); adapter == nil {
		t.Fatal("Fabric OS SSH did not select a concrete adapter")
	}
}

func TestHardwareBridgeMapsLegacyUnknownHostKeyPolicy(t *testing.T) {
	target := domain.Target{
		ID:         "fabric-ssh-legacy",
		Name:       "Fabric switch legacy compatibility",
		CheckerKey: domain.CheckerHardware,
		Endpoint:   "switch.example.invalid:22",
		Configuration: map[string]string{
			"platform":         "fabric-os",
			"protocol":         "ssh",
			"transportWarning": "Approved legacy SSH host-key compatibility for this switch",
		},
		Transport: domain.TransportPolicy{AcceptUnknownSSHHostKeys: true},
	}
	local, diagnostic := hardwareTarget(target)
	if diagnostic.present() {
		t.Fatalf("diagnostic = %#v, want supported legacy SSH setting", diagnostic)
	}
	if !local.SSH.AcceptUnknownHostKeys || local.SSH.ExpectedFingerprint != "" {
		t.Fatalf("SSH policy = %#v, want accept-unknown enabled without a persisted pin", local.SSH)
	}
	if _, diagnostic := newHardwareSSHPort(local, credential.Material{}); diagnostic.present() {
		t.Fatalf("SSH port construction diagnostic = %#v, want deferred credential/network validation", diagnostic)
	}
}

func TestServiceChecksConfigMapsNativeHostAndInboundComponents(t *testing.T) {
	hostTarget := domain.Target{
		ID:         "service-host",
		Name:       "Service host",
		CheckerKey: domain.CheckerServiceChecks,
		Endpoint:   "host.example.invalid:22",
		Configuration: map[string]string{
			"component":                     "host",
			"filesystemPaths":               "/,/u01,/u02",
			"cpuWarningPercent":             "65",
			"cpuCriticalPercent":            "85",
			"memoryAvailableWarningPercent": "40",
		},
		CredentialProfileID: "ssh-profile",
		Transport:           domain.TransportPolicy{SSHFingerprint: "sha256:host-pinned"},
	}
	hostConfig, diagnostic := serviceChecksConfig(hostTarget)
	if diagnostic.present() || len(hostConfig.Hosts) != 1 || len(hostConfig.Hosts[0].Filesystems) != 3 {
		t.Fatalf("host config = %#v, diagnostic=%#v", hostConfig, diagnostic)
	}
	if hostConfig.Hosts[0].PinnedSSHFingerprint != "sha256:host-pinned" {
		t.Fatalf("host fingerprint = %q, want pinned value", hostConfig.Hosts[0].PinnedSSHFingerprint)
	}
	if hostConfig.Hosts[0].Thresholds.CPUWarningPercent != 65 || hostConfig.Hosts[0].Thresholds.CPUCriticalPercent != 85 || hostConfig.Hosts[0].Thresholds.MemoryAvailableWarningPct != 40 {
		t.Fatalf("host thresholds = %#v, want migrated thresholds", hostConfig.Hosts[0].Thresholds)
	}
	_, sshFactory, sftpFactory, diagnostic := newServiceChecksTransports(hostConfig, nil)
	if diagnostic.present() || sshFactory == nil || sftpFactory != nil {
		t.Fatalf("host transports = ssh=%T sftp=%T diagnostic=%#v", sshFactory, sftpFactory, diagnostic)
	}

	inboundTarget := domain.Target{
		ID:         "service-inbound",
		Name:       "Inbound file",
		CheckerKey: domain.CheckerServiceChecks,
		Endpoint:   "sftp.example.invalid:22",
		Configuration: map[string]string{
			"component": "inbound-file",
			"folder":    "/inbound/morning",
			"timezone":  "Asia/Bangkok",
		},
		CredentialProfileID: "sftp-profile",
		Transport:           domain.TransportPolicy{SSHFingerprint: "sha256:sftp-pinned"},
	}
	inboundConfig, diagnostic := serviceChecksConfig(inboundTarget)
	if diagnostic.present() || len(inboundConfig.Inbound) != 1 {
		t.Fatalf("inbound config = %#v, diagnostic=%#v", inboundConfig, diagnostic)
	}
	if inboundConfig.Inbound[0].Folder != "/inbound/morning" || inboundConfig.Inbound[0].PinnedSSHFingerprint != "sha256:sftp-pinned" {
		t.Fatalf("inbound target = %#v, want folder and pinned fingerprint", inboundConfig.Inbound[0])
	}
	_, sshFactory, sftpFactory, diagnostic = newServiceChecksTransports(inboundConfig, nil)
	if diagnostic.present() || sshFactory != nil || sftpFactory == nil {
		t.Fatalf("inbound transports = ssh=%T sftp=%T diagnostic=%#v", sshFactory, sftpFactory, diagnostic)
	}
}

func TestServiceCheckHTTPStatusUsesConfiguredEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/health" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	target := domain.Target{
		ID: "public-http", Name: "Health API", CheckerKey: domain.CheckerServiceChecks,
		Endpoint: server.URL + "/health", Transport: domain.TransportPolicy{AllowInsecureHTTP: true},
		Configuration: map[string]string{"component": "http-health", "expectedStatus": "204"},
	}
	checker := newServiceChecksChecker(nil)
	if got := checker.Validate(target); len(got) != 0 {
		t.Fatalf("validation = %#v", got)
	}
	if got := checker.TestConnection(context.Background(), target); got.Status != domain.StatusOK {
		t.Fatalf("connection = %#v", got)
	}
	if got := checker.Run(context.Background(), domain.RunRequest{RunID: "public-test", Target: target}, nil); got.Status != domain.StatusOK {
		t.Fatalf("run = %#v", got)
	}
	target.Configuration["expectedStatus"] = "200"
	if got := checker.TestConnection(context.Background(), target); got.Status != domain.StatusWarning {
		t.Fatalf("connection with wrong expected status = %#v", got)
	}
}

func TestRedfishBridgeUsesConcreteReadOnlyHTTPAdapter(t *testing.T) {
	var methods []string
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		methods = append(methods, request.Method)
		paths = append(paths, request.URL.Path)
		if request.Method != http.MethodGet {
			writer.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if request.URL.Path != "/redfish/v1/" {
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"RedfishVersion":"1.15","Name":"Server","Status":{"Health":"OK"}}`))
	}))
	defer server.Close()

	target := domain.Target{
		ID:         "hardware-http",
		Name:       "Redfish controller",
		CheckerKey: domain.CheckerHardware,
		Endpoint:   server.URL,
		Configuration: map[string]string{
			"platform":         "redfish",
			"protocol":         "redfish",
			"transportWarning": "test-only explicit HTTP exception",
		},
		Transport: domain.TransportPolicy{AllowInsecureHTTP: true},
	}

	connection := FeatureCheckers()[domain.CheckerHardware].TestConnection(context.Background(), target)
	if connection.Status != domain.StatusOK {
		t.Fatalf("connection = %#v, want concrete Redfish adapter to reach HTTP endpoint", connection)
	}
	if len(methods) != 1 || methods[0] != http.MethodGet || len(paths) != 1 || paths[0] != "/redfish/v1/" {
		t.Fatalf("requests = methods=%v paths=%v, want one fixed-path GET", methods, paths)
	}
}

func TestPrimeraBridgeUsesLegacyCredentialsSessionBeforeReads(t *testing.T) {
	provider := credential.NewMemoryProvider()
	if err := provider.Put(context.Background(), "primera-profile", credential.Material{Username: "reader", Password: "fixture-secret"}); err != nil {
		t.Fatal(err)
	}
	var methods []string
	var paths []string
	var sessionKey string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		methods = append(methods, request.Method)
		paths = append(paths, request.URL.Path)
		if request.Method == http.MethodPost && request.URL.Path == "/api/v1/credentials" {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"key":"fixture-session-key"}`))
			return
		}
		if request.Method != http.MethodGet || request.URL.Path != "/api/v1/system" {
			writer.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		sessionKey = request.Header.Get("X-HP3PAR-WSAPI-SessionKey")
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"Name":"Primera","Status":{"Health":"OK"}}`))
	}))
	defer server.Close()

	target := domain.Target{
		ID:                  "primera-bridge",
		Name:                "Primera",
		CheckerKey:          domain.CheckerHardware,
		Endpoint:            server.URL,
		CredentialProfileID: "primera-profile",
		Configuration:       map[string]string{"platform": "hpe-primera", "protocol": "rest", "transportWarning": "test-only explicit HTTP exception"},
		Transport:           domain.TransportPolicy{AllowInsecureHTTP: true},
	}
	connection := FeatureCheckers(provider)[domain.CheckerHardware].TestConnection(context.Background(), target)
	if connection.Status != domain.StatusOK {
		t.Fatalf("Primera connection = %#v, want credential-session-authenticated OK", connection)
	}
	if len(methods) != 2 || methods[0] != http.MethodPost || paths[0] != "/api/v1/credentials" || methods[1] != http.MethodGet || paths[1] != "/api/v1/system" {
		t.Fatalf("Primera requests = methods=%v paths=%v, want reviewed POST then GET", methods, paths)
	}
	if sessionKey != "fixture-session-key" {
		t.Fatalf("Primera session header = %q, want fixture session key", sessionKey)
	}
}

func TestONTAPBridgeUsesLegacyHealthProjectionAndHALAccept(t *testing.T) {
	var query, accept string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		query = request.URL.Query().Get("fields")
		accept = request.Header.Get("Accept")
		writer.Header().Set("Content-Type", "application/hal+json")
		_, _ = writer.Write([]byte(`{"name":"cluster-1","health":"ok"}`))
	}))
	defer server.Close()

	target := domain.Target{
		ID:            "ontap-bridge",
		Name:          "ONTAP",
		CheckerKey:    domain.CheckerHardware,
		Endpoint:      server.URL,
		Configuration: map[string]string{"platform": "ontap", "protocol": "rest", "transportWarning": "test-only explicit HTTP exception"},
		Transport:     domain.TransportPolicy{AllowInsecureHTTP: true},
	}
	connection := FeatureCheckers()[domain.CheckerHardware].TestConnection(context.Background(), target)
	if connection.Status != domain.StatusOK {
		t.Fatalf("ONTAP connection = %#v, want OK", connection)
	}
	if query != "name,version,health" || accept != "application/hal+json" {
		t.Fatalf("ONTAP request query/Accept = %q/%q, want cluster health projection and HAL JSON", query, accept)
	}
}

func TestLegacyVendorFallbackPortsRemainTLSOnlyAndFixed(t *testing.T) {
	primeraOrigin, err := url.Parse("https://primera.example")
	if err != nil {
		t.Fatal(err)
	}
	primera := primeraCandidateOrigins(primeraOrigin)
	if len(primera) != 2 || primera[0].Host != "primera.example" || primera[1].Host != "primera.example:8080" {
		t.Fatalf("Primera candidate origins = %#v, want only configured TLS origin and legacy :8080", primera)
	}

	lenovoOrigin, err := url.Parse("https://lenovo.example")
	if err != nil {
		t.Fatal(err)
	}
	lenovo := lenovoCandidateOrigins(lenovoOrigin)
	if len(lenovo) != 2 || lenovo[0].Host != "lenovo.example" || lenovo[1].Host != "lenovo.example:8443" {
		t.Fatalf("Lenovo candidate origins = %#v, want only configured TLS origin and legacy :8443", lenovo)
	}

	plainHTTP, err := url.Parse("http://management.example")
	if err != nil {
		t.Fatal(err)
	}
	if got := primeraCandidateOrigins(plainHTTP); len(got) != 1 {
		t.Fatalf("Primera added a non-TLS fallback: %#v", got)
	}
	if got := lenovoCandidateOrigins(plainHTTP); len(got) != 1 {
		t.Fatalf("Lenovo added a non-TLS fallback: %#v", got)
	}
}

func TestLenovoRetriesPrimaryHTTP200WhenBodyIsNotJSON(t *testing.T) {
	if lenovoResponseUsable(hardware.HTTPResponse{StatusCode: http.StatusOK, Body: []byte("<html>login</html>")}, nil) {
		t.Fatal("HTML response from the default port must allow the legacy :8443 fallback")
	}
	if lenovoResponseUsable(hardware.HTTPResponse{StatusCode: http.StatusOK, Body: []byte(`{"status":"success"}`)}, nil) {
		t.Fatal("JSON API envelope without array health must allow the legacy :8443 fallback")
	}
	if !lenovoResponseUsable(hardware.HTTPResponse{StatusCode: http.StatusOK, Body: []byte(`[{"status":"optimal"}]`)}, nil) {
		t.Fatal("valid JSON health response should use the current Lenovo origin")
	}
}

func TestServiceChecksRetiredWebLogicDoesNotConnect(t *testing.T) {
	var called atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		called.Store(true)
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	checker := FeatureCheckers()[domain.CheckerServiceChecks]
	for _, configuration := range []map[string]string{
		{"component": "weblogic"},
		{"componentType": " WEBLOGIC-RUNTIME "},
	} {
		target := domain.Target{ID: "retired", Name: "Retired", CheckerKey: domain.CheckerServiceChecks, Endpoint: server.URL, Configuration: configuration}
		if !domain.RetiredWebLogic(target) || len(checker.Validate(target)) == 0 {
			t.Fatalf("retired configuration accepted: %v", configuration)
		}
		if result := checker.TestConnection(context.Background(), target); result.Status != domain.StatusUnknown || result.CapabilityCode != "unsupported_component" {
			t.Fatalf("connection = %+v", result)
		}
		if result := checker.Run(context.Background(), domain.RunRequest{Target: target}, nil); result.Status != domain.StatusUnknown {
			t.Fatalf("run = %+v", result)
		}
	}
	if called.Load() {
		t.Fatal("retired target contacted its configured endpoint")
	}
}

func TestRedfishBridgeRejectsEndpointQueryBeforeNetwork(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		called = true
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	target := domain.Target{
		ID:         "hardware-query",
		Name:       "Redfish controller",
		CheckerKey: domain.CheckerHardware,
		Endpoint:   server.URL + "?token=should-not-be-forwarded",
		Configuration: map[string]string{
			"platform":         "redfish",
			"transportWarning": "test-only explicit HTTP exception",
		},
		Transport: domain.TransportPolicy{AllowInsecureHTTP: true},
	}
	connection := FeatureCheckers()[domain.CheckerHardware].TestConnection(context.Background(), target)
	if connection.Status != domain.StatusUnknown || connection.CapabilityCode != "invalid_endpoint" {
		t.Fatalf("connection = %#v, want invalid endpoint diagnostic", connection)
	}
	if called {
		t.Fatal("endpoint query should be rejected before issuing an HTTP request")
	}
}

func TestServiceChecksCredentialReachesFakeTransportOnly(t *testing.T) {
	const marker = "service-checks-marker-never-output"
	var receivedAuthorization string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		receivedAuthorization = request.Header.Get("Authorization")
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte("[{\"name\":\"osb_server1\",\"state\":\"RUNNING\",\"healthState\":\"HEALTH_OK\"}]"))
	}))
	defer server.Close()

	provider := credential.NewMemoryProvider()
	if err := provider.Put(context.Background(), "provider-ref", credential.Material{Username: "svc-reader", Password: marker}); err != nil {
		t.Fatal(err)
	}
	target := domain.Target{
		ID:                  "service-credential",
		Name:                "HTTP API",
		CheckerKey:          domain.CheckerServiceChecks,
		Endpoint:            server.URL,
		CredentialProfileID: "profile-id",
		Configuration:       map[string]string{"component": "http-health"},
		Transport:           domain.TransportPolicy{AllowInsecureHTTP: true},
	}
	result := FeatureCheckers(provider)[domain.CheckerServiceChecks].Run(context.Background(), domain.RunRequest{
		RunID:         "run-service-credential",
		Target:        target,
		CredentialRef: "provider-ref",
	}, nil)
	wantAuthorization := "Basic " + base64.StdEncoding.EncodeToString([]byte("svc-reader:"+marker))
	if receivedAuthorization != wantAuthorization {
		t.Fatalf("authorization = %q, want %q", receivedAuthorization, wantAuthorization)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), marker) {
		t.Fatalf("SERVICE-CHECKS result leaked credential marker: %s", encoded)
	}
}

func TestHardwareCredentialReachesFakeTransportOnly(t *testing.T) {
	const marker = "hardware-marker-never-output"
	var received []string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		received = append(received, request.Header.Get("Authorization"))
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte("{\"RedfishVersion\":\"1.15\",\"Name\":\"Server\",\"Status\":{\"Health\":\"OK\"}}"))
	}))
	defer server.Close()

	provider := credential.NewMemoryProvider()
	if err := provider.Put(context.Background(), "provider-ref", credential.Material{Token: marker}); err != nil {
		t.Fatal(err)
	}
	target := domain.Target{
		ID:                  "hardware-credential",
		Name:                "Redfish controller",
		CheckerKey:          domain.CheckerHardware,
		Endpoint:            server.URL,
		CredentialProfileID: "profile-id",
		Configuration:       map[string]string{"platform": "redfish", "protocol": "redfish", "transportWarning": "test-only explicit HTTP exception"},
		Transport:           domain.TransportPolicy{AllowInsecureHTTP: true},
	}
	result := FeatureCheckers(provider)[domain.CheckerHardware].Run(context.Background(), domain.RunRequest{
		RunID:         "run-hardware-credential",
		Target:        target,
		CredentialRef: "provider-ref",
	}, nil)
	if len(received) == 0 {
		t.Fatal("hardware checker did not reach fake transport")
	}
	for _, authorization := range received {
		if authorization != "Bearer "+marker {
			t.Fatalf("authorization = %q, want bearer credential", authorization)
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), marker) {
		t.Fatalf("hardware result leaked credential marker: %s", encoded)
	}
}
