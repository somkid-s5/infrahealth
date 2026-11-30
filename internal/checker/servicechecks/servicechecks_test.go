package servicechecks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, time.September, 11, 9, 14, 0, 0, time.UTC)

func testFixture(t *testing.T, name string) []byte {
	t.Helper()
	value, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "servicechecks", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return value
}

func testClock() Clock { return func() time.Time { return testNow } }

func validWebLogicConfig() WebLogicConfig {
	return WebLogicConfig{ID: "wl-01", Name: "WebLogic Runtime", Endpoint: "https://wls.example.test:7002", RuntimeName: "osb_server1", CredentialProfileID: "cred-wls", Timeout: 2 * time.Second, Transport: DefaultTransportPolicy()}
}

func validHostTarget(id string) HostTarget {
	return HostTarget{ID: id, Name: id, Address: id + ".example.test", CredentialProfileID: "cred-ssh", Timeout: 2 * time.Second, Filesystems: []FilesystemTarget{{Path: "/"}, {Path: "/u01"}}, Thresholds: DefaultHostThresholds()}
}

func validInboundTarget(id string) InboundFileTarget {
	return InboundFileTarget{ID: id, Label: id, Host: "sftp.example.test", Folder: "/inbound/" + id, CredentialProfileID: "cred-sftp", Timeout: 2 * time.Second}
}

func TestAggregateStatusUsesCriticalWarningUnknownOKPrecedence(t *testing.T) {
	cases := []struct {
		name   string
		input  []HealthStatus
		expect HealthStatus
	}{
		{name: "empty", expect: StatusUnknown},
		{name: "healthy", input: []HealthStatus{StatusOK, StatusOK}, expect: StatusOK},
		{name: "unknown below warning", input: []HealthStatus{StatusUnknown, StatusWarning}, expect: StatusWarning},
		{name: "critical wins", input: []HealthStatus{StatusCritical, StatusWarning, StatusUnknown}, expect: StatusCritical},
		{name: "invalid becomes unknown", input: []HealthStatus{StatusOK, "HEALTHY"}, expect: StatusUnknown},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := AggregateStatus(testCase.input...); got != testCase.expect {
				t.Fatalf("AggregateStatus(%v) = %s, want %s", testCase.input, got, testCase.expect)
			}
		})
	}
}

func TestWebLogicGoldenAndFailureIsolation(t *testing.T) {
	healthyBody := testFixture(t, "weblogic_healthy.json")
	cases := []struct {
		name       string
		body       []byte
		requestErr error
		wantStatus HealthStatus
		wantCode   string
	}{
		{name: "healthy", body: healthyBody, wantStatus: StatusOK},
		{name: "empty", body: testFixture(t, "weblogic_empty.json"), wantStatus: StatusUnknown, wantCode: "malformed_response"},
		{name: "malformed", body: testFixture(t, "weblogic_malformed.json"), wantStatus: StatusUnknown, wantCode: "malformed_response"},
		{name: "timeout", requestErr: context.DeadlineExceeded, wantStatus: StatusUnknown, wantCode: "timeout"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			checker := WebLogicChecker{Clock: testClock(), HTTP: HTTPGetterFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
				return HTTPResponse{StatusCode: 200, Body: testCase.body}, testCase.requestErr
			})}
			result := checker.Run(context.Background(), validWebLogicConfig())
			if result.Status != testCase.wantStatus {
				t.Fatalf("status = %s, want %s (%+v)", result.Status, testCase.wantStatus, result)
			}
			if testCase.wantCode != "" && result.ErrorCode != testCase.wantCode {
				t.Fatalf("error code = %q, want %q", result.ErrorCode, testCase.wantCode)
			}
		})
	}

	missing := validWebLogicConfig()
	missing.RuntimeName = "does-not-exist"
	result := AssessWebLogic(context.Background(), missing, HTTPGetterFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return HTTPResponse{StatusCode: 200, Body: healthyBody}, nil
	}))
	if result.Status != StatusUnknown || result.ErrorCode != "runtime_not_found" {
		t.Fatalf("missing runtime = %+v", result)
	}
}

func TestWebLogicExplicitHTTPExceptionIsVisibleAndReadOnly(t *testing.T) {
	config := validWebLogicConfig()
	config.Endpoint = "http://wls.example.test:7001"
	if len(ValidateWebLogicConfig(config)) == 0 {
		t.Fatal("HTTP without explicit exception was accepted")
	}
	config.Transport.AllowInsecureHTTP = true
	var got HTTPRequest
	result := (WebLogicChecker{Clock: testClock(), HTTP: HTTPGetterFunc(func(_ context.Context, request HTTPRequest) (HTTPResponse, error) {
		got = request
		return HTTPResponse{StatusCode: 200, Body: testFixture(t, "weblogic_healthy.json")}, nil
	})}).Run(context.Background(), config)
	if result.Status != StatusOK || !result.TransportRisk.InsecureHTTP || result.TransportRisk.Warning == "" {
		t.Fatalf("explicit HTTP exception was not represented: %+v", result)
	}
	if strings.Contains(strings.ToUpper(got.URL), "POST") || !strings.Contains(got.URL, "serverRuntimes") {
		t.Fatalf("unexpected WebLogic operation URL: %q", got.URL)
	}
}

func TestWebLogicEndpointPreservesDirectRuntimeResource(t *testing.T) {
	const configured = "http://192.0.2.10:7001/management/weblogic/latest/domainRuntime/serverRuntimes/example_server"
	got, err := webLogicEndpoint(configured)
	if err != nil {
		t.Fatalf("webLogicEndpoint() error = %v", err)
	}
	if got != configured {
		t.Fatalf("webLogicEndpoint() = %q, want the configured runtime resource %q", got, configured)
	}

	collection, err := webLogicEndpoint("https://wls.example.test:7002")
	if err != nil {
		t.Fatalf("webLogicEndpoint(collection) error = %v", err)
	}
	if !strings.HasSuffix(collection, "/management/weblogic/latest/serverRuntimes?fields=name%2Cstate%2ChealthState") {
		t.Fatalf("collection endpoint = %q, want legacy collection path and requested fields", collection)
	}
}

func TestHostParsersAndPerHostFailureIsolation(t *testing.T) {
	if cpu, err := ParseCPU(string(testFixture(t, "host_cpu.txt"))); err != nil || cpu != 22.5 {
		t.Fatalf("CPU parse = %v, %v", cpu, err)
	}
	memory, err := ParseMemory(string(testFixture(t, "host_memory.txt")))
	if err != nil || memory.AvailablePercent < 47 || memory.AvailablePercent > 49 {
		t.Fatalf("memory parse = %+v, %v", memory, err)
	}
	filesystems, err := ParseFilesystems(string(testFixture(t, "host_filesystems.txt")))
	if err != nil || filesystems["/u01"].UsedPercent != 90 {
		t.Fatalf("filesystem parse = %+v, %v", filesystems, err)
	}
	pools, _ := ParseZFSPools(string(testFixture(t, "zfs_pools.txt")))
	devices, _ := ParseZFSDevices(string(testFixture(t, "zfs_devices.txt")))
	if len(pools) != 1 || len(devices) != 2 {
		t.Fatalf("ZFS parse pools=%+v devices=%+v", pools, devices)
	}

	good := validHostTarget("host-good")
	good.Filesystems = []FilesystemTarget{{Path: "/"}}
	bad := validHostTarget("host-bad")
	results := AssessHosts(context.Background(), []HostTarget{good, bad}, SSHFactoryFunc(func(_ context.Context, target HostTarget) (SSHReadClient, error) {
		if target.ID == bad.ID {
			return nil, errors.New("credential should not be exposed")
		}
		return SSHReadClientFunc(func(_ context.Context, operation SSHOperation) (string, error) {
			switch operation {
			case SSHDetectOS:
				return "Linux\n", nil
			case SSHHostCPU:
				return string(testFixture(t, "host_cpu.txt")), nil
			case SSHHostMemory:
				return string(testFixture(t, "host_memory.txt")), nil
			case SSHFilesystems:
				return string(testFixture(t, "host_filesystems.txt")), nil
			case SSHZFSPools:
				return string(testFixture(t, "zfs_pools.txt")), nil
			case SSHZFSDevices:
				return string(testFixture(t, "zfs_devices.txt")), nil
			default:
				return "", errors.New("operation not allowlisted")
			}
		}), nil
	}),
	)
	if len(results) != 2 || results[0].Status != StatusOK || results[1].Status != StatusUnknown {
		t.Fatalf("host isolation results = %+v", results)
	}
}

func TestHostOSPlansAndLegacyUnixParsers(t *testing.T) {
	for _, testCase := range []struct {
		os         string
		memory     SSHOperation
		filesystem SSHOperation
		pageSize   SSHOperation
		ok         bool
	}{
		{os: "Linux", memory: SSHHostMemory, filesystem: SSHFilesystems, ok: true},
		{os: "SunOS", memory: SSHHostMemorySunOS, filesystem: SSHFilesystemsSunOS, pageSize: SSHHostMemoryPageSize, ok: true},
		{os: "AIX", memory: SSHHostMemoryAIX, filesystem: SSHFilesystemsSunOS, ok: true},
		{os: "FreeBSD", ok: false},
	} {
		plan, ok := hostCommandPlan(testCase.os)
		if ok != testCase.ok {
			t.Fatalf("hostCommandPlan(%q) supported=%v, want %v", testCase.os, ok, testCase.ok)
		}
		if !ok {
			continue
		}
		if plan.memory != testCase.memory || plan.filesystems != testCase.filesystem || plan.pageSize != testCase.pageSize {
			t.Fatalf("hostCommandPlan(%q) = %+v", testCase.os, plan)
		}
	}

	vmstat := "procs -----------memory---------- ---swap-- -----io---- -system-- ------cpu-----\nr b swpd free buff cache si so bi bo in cs us sy id wa st\n1 0 0 100 2 3 0 0 1 2 3 4 8 2 90 0 0\n1 0 0 100 2 3 0 0 1 2 3 4 10 5 85 0 0\n"
	if cpu, err := ParseCPU(vmstat); err != nil || cpu != 15 {
		t.Fatalf("vmstat CPU parse = %v, %v; want 15", cpu, err)
	}

	sunOSMemory := "unix:0:system_pages:physmem 1000\nunix:0:system_pages:freemem 250\n"
	if memory, err := ParseSunOSMemory(sunOSMemory, "8192\n"); err != nil || memory.TotalBytes != 8192000 || memory.AvailableBytes != 2048000 || memory.AvailablePercent != 25 {
		t.Fatalf("SunOS memory parse = %+v, %v", memory, err)
	}
	if _, err := ParseSunOSMemory(sunOSMemory, "not-a-page-size\n"); err == nil {
		t.Fatal("invalid SunOS page size was accepted")
	}

	aixMemory := "               size       inuse        free        pin     virtual\nmemory          8192000    7000000     1192000     100000   7100000\n"
	if memory, err := ParseAIXMemory(aixMemory); err != nil || memory.TotalBytes != 8192000*1024 || memory.AvailableBytes != 1192000*1024 {
		t.Fatalf("AIX memory parse = %+v, %v", memory, err)
	}

	sunOSPools, err := ParseZFSPools("  pool: rpool\n state: ONLINE\nconfig:\n\n        NAME  STATE\n        rpool ONLINE\n")
	if err != nil || len(sunOSPools) != 1 || sunOSPools[0].Name != "rpool" || sunOSPools[0].State != "ONLINE" {
		t.Fatalf("SunOS zpool status parse = %+v, %v", sunOSPools, err)
	}
}

func TestAggregateValidationReportsMissingConfigurationField(t *testing.T) {
	inbound := validInboundTarget("cs-file")
	inbound.CredentialProfileID = ""
	result := (ServiceChecksChecker{Clock: testClock()}).Run(context.Background(), ServiceChecksConfig{ID: "service", Name: "SERVICE-CHECKS", Inbound: []InboundFileTarget{inbound}})
	if result.Status != StatusUnknown || !strings.Contains(result.Summary, "inbound[0].credentialProfileId") {
		t.Fatalf("configuration error omitted its field: %+v", result)
	}
}

func TestSSHCommandSetIsImmutableAndReadOnly(t *testing.T) {
	for _, operation := range AllowedSSHOperations() {
		command, ok := FixedSSHCommand(operation)
		if !ok || strings.Contains(strings.ToLower(command), "rm ") || strings.Contains(strings.ToLower(command), "reboot") || strings.Contains(strings.ToLower(command), "shutdown") {
			t.Fatalf("unsafe or missing fixed operation %q: %q", operation, command)
		}
	}
	if _, ok := FixedSSHCommand(SSHOperation("arbitrary.shell")); ok {
		t.Fatal("arbitrary SSH operation was accepted")
	}
}

func TestInboundChecksRecentMatchingNonEmptyFiles(t *testing.T) {
	target := validInboundTarget("file-arrival")
	target.FilenamePattern, target.MaxAgeMinutes = "*.csv", 90
	for _, test := range []struct {
		name  string
		files []RemoteFile
		want  HealthStatus
	}{
		{"fresh", []RemoteFile{{Name: "report.csv", Size: 42, ModTime: testNow.Add(-time.Hour)}}, StatusOK},
		{"late", []RemoteFile{{Name: "report.csv", Size: 42, ModTime: testNow.Add(-2 * time.Hour)}}, StatusWarning},
		{"ignored", []RemoteFile{{Name: "report.txt", Size: 42, ModTime: testNow}, {Name: "empty.csv", ModTime: testNow}}, StatusWarning},
	} {
		t.Run(test.name, func(t *testing.T) {
			checker := InboundChecker{Clock: testClock(), SFTP: SFTPFactoryFunc(func(context.Context, InboundFileTarget) (SFTPReadOnlyClient, error) {
				return SFTPReadOnlyClientFunc{ListFunc: func(context.Context, string) ([]RemoteFile, error) { return test.files, nil }}, nil
			})}
			if got := checker.Run(context.Background(), target); got.Status != test.want {
				t.Fatalf("file arrival status = %s, want %s", got.Status, test.want)
			}
		})
	}
}

func TestAggregateRetainsPartialResultsAndSanitizesMeasurements(t *testing.T) {
	config := ServiceChecksConfig{ID: "service", Name: "SERVICE-CHECKS", Timeout: 3 * time.Second, Hosts: []HostTarget{validHostTarget("host-bad")}, Inbound: []InboundFileTarget{validInboundTarget("file-arrival")}, HTTPHealth: &HTTPHealthConfig{ID: "http-health", Name: "Health", Endpoint: "https://health.example.invalid", Transport: DefaultTransportPolicy()}}
	checker := ServiceChecksChecker{
		Clock: testClock(),
		HTTP: HTTPGetterFunc(func(_ context.Context, request HTTPRequest) (HTTPResponse, error) {
			if strings.Contains(request.URL, "serverRuntimes") {
				return HTTPResponse{StatusCode: 200, Body: testFixture(t, "weblogic_healthy.json")}, nil
			}
			return HTTPResponse{StatusCode: 200, Body: []byte("ok")}, nil
		}),
		SSH: SSHFactoryFunc(func(context.Context, HostTarget) (SSHReadClient, error) { return nil, errors.New("host unavailable") }),
		SFTP: SFTPFactoryFunc(func(context.Context, InboundFileTarget) (SFTPReadOnlyClient, error) {
			return SFTPReadOnlyClientFunc{ListFunc: func(context.Context, string) ([]RemoteFile, error) { return nil, nil }}, nil
		}),
	}
	result := checker.Run(context.Background(), config)
	if result.Status != StatusWarning || !result.Partial || len(result.Components) != 3 {
		t.Fatalf("aggregate result = %+v", result)
	}
	result.Components[0].Measurements["password"] = "do-not-export"
	safe := result.Safe()
	if _, exists := safe.Components[0].Measurements["password"]; exists {
		t.Fatalf("secret measurement survived result sanitization: %#v", safe.Components[0].Measurements)
	}
}
